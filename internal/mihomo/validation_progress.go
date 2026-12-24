package mihomo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

type validationProgressKey struct{}

type candidateGeoKey struct{}

// Each reuse supplies a different local version. Once those are exhausted
// the resolver can start one download for this database.
type prepareCandidateGeo func(context.Context, geodata.Asset, func(download.Progress)) (reused bool, err error)

type candidateGeoResolver struct {
	files   map[string]geodata.Asset
	prepare prepareCandidateGeo
}

// WithCandidateGeo binds the files redirected by CandidateConfig to this probe.
// Only the application can supply a downloader and its isolated destination.
func WithCandidateGeo(ctx context.Context, files map[string]geodata.Asset, prepare prepareCandidateGeo) context.Context {
	return context.WithValue(ctx, candidateGeoKey{}, candidateGeoResolver{files, prepare})
}

// WithValidationProgress reports only known filenames and local byte counts.
// Calls are serialized. An empty Detail ends the download phase.
func WithValidationProgress(ctx context.Context, report func(download.Progress)) context.Context {
	return context.WithValue(ctx, validationProgressKey{}, report)
}

// TrackValidation scopes the latest sample to one validation job.
func TrackValidation(ctx context.Context) (context.Context, func() download.Progress) {
	var current atomic.Pointer[download.Progress]
	return WithValidationProgress(ctx, func(p download.Progress) { current.Store(&p) }), func() download.Progress {
		if p := current.Load(); p != nil {
			return *p
		}
		return download.Progress{}
	}
}

// Mihomo streams these files to its private -d directory but does not
// expose the response length. Never issue a second request to a profile URL.
func watchValidationFile(ctx context.Context, data, file string, report func(download.Progress)) func() {
	p := download.Progress{Stage: "geodata", Detail: file}
	report(p)
	path := filepath.Join(data, file)
	return download.WatchFile(ctx, p, func() (os.FileInfo, error) { return os.Lstat(path) }, report)
}

// One deadline covers all passes, including transfers by either downloader.
func runValidation(ctx context.Context, data string, run func(context.Context, *validationOutput) error) error {
	bounded, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	resolver, _ := ctx.Value(candidateGeoKey{}).(candidateGeoResolver)
	report, _ := ctx.Value(validationProgressKey{}).(func(download.Progress))
	fetched := make(map[string]bool)
	for {
		if err := bounded.Err(); err != nil {
			return err
		}
		file, err := validationPass(bounded, data, resolver.files, report, run)
		asset, needed := resolver.files[file]
		if needed && bounded.Err() == nil {
			if fetched[file] {
				if err != context.Canceled {
					return err
				}
				// Never loop if the core refuses a verified file.
				return geoRejected(file)
			}
			var reused bool
			reused, err = resolver.prepare(bounded, asset, report)
			fetched[file] = !reused
			if report != nil {
				report(download.Progress{})
			}
			if err == nil && bounded.Err() == nil {
				continue
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if bounded.Err() != nil && file != "" {
			if needed {
				return diag.New("diagnostic.config.geoDownloadTimeout", "downloading %s timed out", file)
			}
			return diag.New("diagnostic.config.validationGeoTimeout", "GeoData download timed out during validation. Check the GEO source and retry.")
		}
		return err
	}
}

// A download by Mihomo suspends the ordinary check timer. A managed file
// instead ends this pass; prepare it only after the probe has exited.
func validationPass(ctx context.Context, data string, managed map[string]geodata.Asset, report func(download.Progress), run func(context.Context, *validationOutput) error) (string, error) {
	const checkLimit = 45 * time.Second
	probe, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	timer := time.AfterFunc(checkLimit, func() { stop(context.DeadlineExceeded) })
	defer timer.Stop()
	var active string
	var stopWatch func()
	out := &validationOutput{diagnostic: limitedOutput{limit: 64 << 10}}
	out.changed = func(file string) {
		if probe.Err() != nil {
			return
		}
		active = file
		if file == "" {
			timer.Reset(checkLimit)
		} else {
			timer.Stop()
		}
		if stopWatch != nil {
			stopWatch()
			stopWatch = nil
		}
		if _, ok := managed[file]; ok {
			stop(nil)
			return
		}
		if report == nil {
			return
		}
		if file == "" {
			report(download.Progress{})
		} else {
			stopWatch = watchValidationFile(probe, data, file, report)
		}
	}
	err := run(probe, out)
	if len(out.line) != 0 {
		out.observe(out.line)
	}
	if stopWatch != nil {
		stopWatch()
		report(download.Progress{})
	}
	if cause := context.Cause(probe); cause != nil {
		return active, cause
	}
	// A valid DAT may lack a requested list. Mihomo fails ordinary rules
	// but can skip a classical provider rule or an attribute and exit zero.
	// An unrelated configuration failure takes precedence over warnings.
	if managed != nil {
		issue := out.failed
		if err == nil {
			issue = out.skipped
		}
		switch {
		case issue.damaged:
			if err != nil {
				return issue.file, err
			}
			return issue.file, geoRejected(issue.file)
		case issue.file == "GeoIP.dat":
			return issue.file, diag.New("diagnostic.config.missingGeoIPRule", "GeoIP.dat lacks a required country list. Check the rule or GeoIP source.")
		case issue.file == "GeoSite.dat":
			return issue.file, diag.New("diagnostic.config.missingGeoSiteRule", "GeoSite.dat lacks a required category or attribute. Check the rule or GeoSite source.")
		}
	}
	return active, err
}

type geoRuleIssue struct {
	file    string
	damaged bool
}

func geoRejected(file string) error {
	return diag.New("diagnostic.config.geoRejected", "Mihomo could not load %s. Check the file or the download URL.", file)
}

// os/exec serializes writes from stdout and stderr to this shared writer.
// Keep scanning after the diagnostic buffer fills. A long line can contain
// an entire subscription. Retain only the envelope and diagnostic suffix.
type validationOutput struct {
	diagnostic limitedOutput
	line       []byte
	file       string
	failed     geoRuleIssue
	skipped    geoRuleIssue
	changed    func(string)
}

func (w *validationOutput) Write(p []byte) (int, error) {
	n, err := w.diagnostic.Write(p)
	for len(p) > 0 {
		part, rest, complete := bytes.Cut(p, []byte{'\n'})
		const limit, head = 512, 128
		if len(w.line)+len(part) > limit {
			// A nested rule can be much longer than the error that follows it.
			n := min(len(part), limit-head)
			w.line = append(w.line, part[:min(len(part), max(0, head-len(w.line)))]...)
			copy(w.line[head:], w.line[len(w.line)-(limit-head-n):])
			w.line = w.line[:limit-n]
			part = part[len(part)-n:]
		}
		w.line = append(w.line, part...)
		if !complete {
			break
		}
		w.observe(w.line)
		w.line = w.line[:0]
		p = rest
	}
	return n, err
}

// Match the log envelope as well as the message. Never forward text captured
// from a rule, URL, parser error or any other part of the core's output.
var validationLog = regexp.MustCompile(`^(?:time="[^"]+" )?level=(?:info|warning) msg="`)

// The standard loader reports the missing list directly. The memory-saving
// loader adds the filename and a decoder prefix. Retain only the file label.
const validationRuleError = `^(?:time="[^"]+" )?level=(?:` +
	`(?:error|fatal) msg="(?:.*\] error: |DNS FallbackGeosite\[\d+\] format error: |dns\.fake-ip-filter\[\d+\] \\"geosite:[^"\\]+\\": )?` +
	`|warning msg="parse classical rule \[.*\] error: )`

var missingGeoList = regexp.MustCompile(validationRuleError +
	`(?:(load GeoSite data error, )(?:failed to decode geodata file: GeoSite\.dat, base error: )?list [^"\\]+ not found(?: in GeoSite\.dat)?` +
	`|\[GeoIP\] (?:failed to decode geodata file: GeoIP\.dat, base error: )?country (?:code )?[^"\\]+ not found(?: in GeoIP\.dat)?)"\r?$`)

var emptyGeoAttribute = regexp.MustCompile(`^(?:time="[^"]+" )?level=warning msg="attribute match no rule: geosite: [^"\\]+@[^"\\]+"\r?$`)

// The streaming loader can read the initial CN entry and discover corruption
// only when decoding a later list. In that case it never logs "invalid".
// Some builds log protobuf's non-breaking space as the literal escape \u00a0.
var damagedGeoDAT = regexp.MustCompile(validationRuleError +
	`(?:(load GeoSite data error, failed to decode geodata file: GeoSite\.dat)|\[GeoIP\] failed to decode geodata file: GeoIP\.dat)` +
	`, base error: (?:proto:(?: |\\u00a0)[^"\\]+|unexpected EOF)"\r?$`)

func (w *validationOutput) observe(line []byte) {
	prefix := validationLog.Find(line)
	if prefix == nil || bytes.HasPrefix(line[len(prefix):], []byte("parse classical rule [")) {
		match := missingGeoList.FindSubmatch(line)
		damaged := match == nil
		if damaged {
			match = damagedGeoDAT.FindSubmatch(line)
		}
		if match == nil {
			return
		}
		issue := geoRuleIssue{file: "GeoIP.dat", damaged: damaged}
		if len(match[1]) > 0 {
			issue.file = "GeoSite.dat"
		}
		if prefix == nil {
			w.failed = issue
		} else {
			w.skipped = issue
		}
		return
	}
	msg := strings.TrimSuffix(string(line[len(prefix):]), "\r")
	var file string
	switch {
	case strings.HasPrefix(msg, "attribute match no rule:") && emptyGeoAttribute.Match(line):
		w.skipped = geoRuleIssue{file: "GeoSite.dat"}
		return
	case msg == `Can't find GeoSite.dat, start download"`, strings.HasPrefix(msg, "GeoSite.dat invalid, remove and download:"):
		file = "GeoSite.dat"
	case msg == `Can't find GeoIP.dat, start download"`, strings.HasPrefix(msg, "GeoIP.dat invalid, remove and download:"):
		file = "GeoIP.dat"
	case msg == `Can't find MMDB, start download"`, msg == `MMDB invalid, remove and download"`:
		file = "geoip.metadb"
	case msg == `Can't find ASN.mmdb, start download"`, msg == `ASN invalid, remove and download"`:
		file = "ASN.mmdb"
	case w.file == "":
		return
	case msg == "Download "+w.file+" finish\"",
		w.file == "GeoIP.dat" && strings.HasPrefix(msg, "Load GeoIP rule: "),
		w.file == "GeoSite.dat" && strings.HasPrefix(msg, "Load GeoSite rule: "),
		strings.HasPrefix(msg, "Initial configuration complete,"):
		// MMDB and some repairs have no separate download-finished line.
	default:
		return
	}
	if file != w.file {
		w.file = file
		w.changed(file)
	}
}
