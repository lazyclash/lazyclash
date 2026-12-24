package mihomo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

func TestValidationOutputReportsOnlyKnownGeoDownloads(t *testing.T) {
	var got []string
	out := validationOutput{diagnostic: limitedOutput{limit: 16}, changed: func(file string) { got = append(got, file) }}
	for _, line := range []string{
		strings.Repeat("x", 70000) + `level=info msg="Can't find GeoIP.dat, start download"`,
		`level=info msg="Can't find https://private.invalid, start download"`,
		`level=error msg="rules[0] Can't find GeoSite.dat, start download"`,
		`time="2026-12-24T12:00:00Z" level=info msg="Can't find GeoSite.dat, start download"`,
		`level=info msg="Download GeoSite.dat finish"`,
		`level=info msg="Can't find GeoIP.dat, start download"`,
		`level=info msg="Download GeoIP.dat finish"`,
		`level=info msg="Can't find MMDB, start download"`,
		`level=info msg="Can't find ASN.mmdb, start download"`,
		`level=info msg="Download ASN.mmdb finish"`,
		`level=warning msg="GeoIP.dat invalid, remove and download: private"`,
		`level=info msg="Load GeoIP rule: private"`,
		`level=warning msg="GeoSite.dat invalid, remove and download: private"`,
		`level=info msg="Load GeoSite rule: private"`,
		`level=warning msg="ASN invalid, remove and download"`,
		`level=warning msg="MMDB invalid, remove and download"`,
		`level=info msg="Initial configuration complete, total time: 100ms"`,
	} {
		for chunk := range slices.Chunk([]byte(line+"\r\n"), 7) {
			if n, err := out.Write(chunk); n != len(chunk) || err != nil {
				t.Fatalf("write: %d, %v", n, err)
			}
		}
	}
	want := []string{"GeoSite.dat", "", "GeoIP.dat", "", "geoip.metadb", "ASN.mmdb", "", "GeoIP.dat", "", "GeoSite.dat", "", "ASN.mmdb", "geoip.metadb", ""}
	if !slices.Equal(got, want) || out.diagnostic.Len() != 16 {
		t.Fatalf("progress = %q, diagnostic size = %d", got, out.diagnostic.Len())
	}
}

const startGeoDownload = `echo "level=info msg=\"Can't find GeoSite.dat, start download\"" >&2
`

func TestValidationDownloadSamples(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		ctx, progress := TrackValidation(t.Context())
		err := runValidation(ctx, dir, func(_ context.Context, out *validationOutput) error {
			start := func(name string) {
				t.Helper()
				out.Write([]byte("level=info msg=\"Can't find " + name + ", start download\"\n"))
				synctest.Wait()
				if p := progress(); p.Detail != name || p.Sample || p.Downloaded != 0 || p.BytesPerSecond != 0 {
					t.Fatalf("stale sample at start: %+v", p)
				}
			}
			tick := func() {
				time.Sleep(500 * time.Millisecond)
				synctest.Wait()
			}
			check := func(size int64, rate float64) {
				t.Helper()
				path := filepath.Join(dir, progress().Detail)
				if err := os.WriteFile(path, make([]byte, size), 0600); err != nil {
					t.Fatal(err)
				}
				tick()
				if p := progress(); !p.Sample || p.Downloaded != size || p.Total != 0 || p.BytesPerSecond != rate {
					t.Fatalf("expected %d bytes at %g B/s, got %+v", size, rate, p)
				}
			}
			start("GeoSite.dat")
			check(1024, 2048)
			check(4096, 4096)
			tick()
			tick()
			if p := progress(); p.Downloaded != 4096 || p.BytesPerSecond != 0 {
				t.Fatalf("stalled: %+v", p)
			}
			check(512, 1024) // Truncated for a new attempt.
			start("GeoIP.dat")
			check(256, 512)
			start("ASN.mmdb")
			if err := os.Symlink("GeoIP.dat", filepath.Join(dir, "ASN.mmdb")); err != nil {
				t.Fatal(err)
			}
			tick()
			if progress().Sample {
				t.Fatal("followed a symlink")
			}
			return nil
		})
		if err != nil || progress().Detail != "" {
			t.Fatalf("finished: %v, %+v", err, progress())
		}
	})
}

func TestValidationLimits(t *testing.T) {
	const start = `level=info msg="Can't find GeoSite.dat, start download"` + "\n"
	const finish = `level=info msg="Download GeoSite.dat finish"` + "\n"
	synctest.Test(t, func(t *testing.T) {
		ctx, file := TrackValidation(t.Context())
		err := runValidation(ctx, t.TempDir(), func(probe context.Context, out *validationOutput) error {
			time.Sleep(40 * time.Second)
			out.Write([]byte(start))
			time.Sleep(2 * time.Minute)
			if probe.Err() != nil || file().Detail != "GeoSite.dat" {
				t.Fatal("download did not suspend ordinary timeout")
			}
			out.Write([]byte(finish))
			if file().Detail != "" {
				t.Fatal("download status did not clear")
			}
			resumed := time.Now()
			<-probe.Done()
			if time.Since(resumed) != 45*time.Second {
				t.Fatal("ordinary timeout was not restored")
			}
			return nil
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("ordinary check: %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, file := TrackValidation(t.Context())
		begin := time.Now()
		err := runValidation(ctx, t.TempDir(), func(probe context.Context, out *validationOutput) error {
			out.Write([]byte(start))
			time.Sleep(4 * time.Minute)
			out.Write([]byte(finish + strings.ReplaceAll(start, "GeoSite", "GeoIP")))
			<-probe.Done()
			return nil
		})
		var d *diag.Error
		if !errors.As(err, &d) || d.Code != "diagnostic.config.validationGeoTimeout" || file().Detail != "" || time.Since(begin) != 5*time.Minute {
			t.Fatalf("result = %v, progress = %q, elapsed = %v", err, file().Detail, time.Since(begin))
		}
	})
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		err := runValidation(t.Context(), t.TempDir(), func(probe context.Context, out *validationOutput) error {
			<-probe.Done()
			return nil
		})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(begin) != 45*time.Second {
			t.Fatalf("ordinary check: %v after %v", err, time.Since(begin))
		}
	})
}

func TestValidationDownloadRespectsCaller(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx, file := TrackValidation(ctx)
	bin := script(t, startGeoDownload+"exec sleep 10")
	done := make(chan error, 1)
	go func() { done <- Validate(ctx, bin, "config", "data") }()
	for deadline := time.Now().Add(3 * time.Second); file().Detail == ""; {
		if time.Now().After(deadline) {
			t.Fatal("download never appeared")
		}
		time.Sleep(time.Millisecond)
	}
	if file().Detail != "GeoSite.dat" {
		t.Fatalf("unexpected file %q", file().Detail)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || file().Detail != "" {
		t.Fatalf("result = %v, progress = %q", err, file().Detail)
	}

	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	if err := Validate(ctx, bin, "config", "data"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lost caller deadline: %v", err)
	}
}

func TestValidationCandidateRoutesOnlyExactDefaults(t *testing.T) {
	urls := geodata.DefaultURLs()
	private := urls["geosite"] + "?custom=1"
	lite := strings.TrimSuffix(urls["geoip"], "geoip.dat") + "geoip-lite.dat"
	raw := []byte("geox-url: {geosite: '" + private + "', geoip: '" + lite + "', mmdb: '" + urls["mmdb"] + "'}\n" +
		"proxies: [{type: http, password: '" + urls["asn"] + "'}]\n")
	original := bytes.Clone(raw)
	probe, _, managed, err := CandidateConfig(raw, t.TempDir(), map[string]bool{"geosite": true, "geoip": true, "mmdb": true})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := decodeConfig(probe)
	if err != nil {
		t.Fatal(err)
	}
	got := cfg["geox-url"].(map[string]any)
	if !bytes.Equal(original, raw) || !bytes.Contains(probe, []byte(urls["asn"])) || got["geosite"] != private || got["geoip"] != lite || len(managed) != 2 {
		t.Fatal("changed the deployed input, an unrelated field or a custom URL")
	}
	for _, asset := range geodata.Defaults() {
		if (asset.Kind == "mmdb" || asset.Kind == "asn") && (managed[asset.Filename] != asset || got[asset.Kind] != "lazyclash://geodata/"+asset.Kind) {
			t.Fatalf("wrong probe route for %s", asset.Kind)
		}
	}
}

func TestValidationManagedDemandIsBoundedAndSerialized(t *testing.T) {
	_, _, managed, err := CandidateConfig([]byte("{}"), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	delete(managed, "GeoSite.dat")
	const custom = `level=info msg="Can't find GeoSite.dat, start download"` + "\n"
	const defaultRequest = `level=info msg="Can't find GeoIP.dat, start download"` + "\n"
	for _, tc := range []struct {
		name, code string
	}{
		{"success", ""},
		{"rejected", "diagnostic.config.geoRejected"},
		{"deadline", "diagnostic.config.geoDownloadTimeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, latest := TrackValidation(t.Context())
				passes, fetches := 0, 0
				inProbe := false
				ctx = WithCandidateGeo(ctx, managed, func(ctx context.Context, asset geodata.Asset, report func(download.Progress)) (bool, error) {
					if asset.Kind != "geoip" || inProbe || fetches != 0 {
						t.Fatal("wrong file, overlapping download or repeated attempt")
					}
					fetches++
					report(download.Progress{Detail: asset.Filename, Total: 123})
					if latest().Total != 123 {
						t.Fatal("lost managed progress")
					}
					if tc.name == "deadline" {
						<-ctx.Done()
						return false, ctx.Err()
					}
					return false, nil
				})
				start := time.Now()
				err := runValidation(ctx, t.TempDir(), func(probe context.Context, out *validationOutput) error {
					inProbe = true
					defer func() { inProbe = false }()
					passes++
					if latest().Detail != "" {
						t.Fatal("previous transfer still displayed")
					}
					if passes == 1 {
						out.Write([]byte(custom))
						time.Sleep(2 * time.Minute)
						if latest().Detail != "GeoSite.dat" || probe.Err() != nil {
							t.Fatal("custom file did not remain with Mihomo")
						}
					} else if tc.name == "success" {
						return nil
					}
					out.Write([]byte(defaultRequest))
					if probe.Err() == nil {
						t.Fatal("managed request left the probe running")
					}
					return probe.Err()
				})
				var d *diag.Error
				if fetches != 1 || latest().Detail != "" || (tc.code == "" && err != nil) ||
					(tc.code != "" && (!errors.As(err, &d) || d.Code != tc.code)) {
					t.Fatalf("passes=%d fetches=%d result=%v", passes, fetches, err)
				}
				if tc.name == "deadline" && time.Since(start) != 5*time.Minute {
					t.Fatalf("each phase got a separate time budget: %v", time.Since(start))
				}
			})
		})
	}
}

func TestValidationCancelledProbeDoesNotDownload(t *testing.T) {
	_, _, managed, err := CandidateConfig([]byte("{}"), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ctx = WithCandidateGeo(ctx, managed, func(context.Context, geodata.Asset, func(download.Progress)) (bool, error) {
		t.Fatal("download after cancellation")
		return false, nil
	})
	err = runValidation(ctx, t.TempDir(), func(_ context.Context, out *validationOutput) error {
		out.Write([]byte(`level=info msg="Can't find ASN.mmdb, start download"` + "\n"))
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled probe: %v", err)
	}
}

func TestValidationRepairsOnlyMissingGeoRules(t *testing.T) {
	_, _, managed, err := CandidateConfig([]byte("{}"), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, line, file string
		success          bool
	}{
		{"site", `level=error msg="rules[0] [GEOSITE,private,DIRECT] error: load GeoSite data error, failed to decode geodata file: GeoSite.dat, base error: list private not found in GeoSite.dat"`, "GeoSite.dat", false},
		{"dns", `level=error msg="load GeoSite data error, list private not found"`, "GeoSite.dat", false},
		{"dns fallback", `level=error msg="DNS FallbackGeosite[0] format error: load GeoSite data error, list private not found"`, "GeoSite.dat", false},
		{"dns fake IP", `level=error msg="dns.fake-ip-filter[3] \"geosite:private\": load GeoSite data error, list private not found"`, "GeoSite.dat", false},
		{"skipped site rule", `level=warning msg="parse classical rule [GEOSITE,private] error: load GeoSite data error, list private not found"`, "GeoSite.dat", true},
		{"skipped country rule", `level=warning msg="parse classical rule [GEOIP,private] error: [GeoIP] country private not found"`, "GeoIP.dat", true},
		{"skipped damaged list", `level=warning msg="parse classical rule [GEOSITE,private] error: load GeoSite data error, failed to decode geodata file: GeoSite.dat, base error: unexpected EOF"`, "GeoSite.dat", true},
		{"ip", `level=error msg="rules[0] [GEOIP,private,DIRECT] error: [GeoIP] failed to decode geodata file: GeoIP.dat, base error: country code private not found in GeoIP.dat"`, "GeoIP.dat", false},
		{"long nested rule", `time="2026" level=error msg="rules[9] [AND,(` + strings.Repeat("private", 2000) + `),DIRECT] error: [GeoIP] country private not found"`, "GeoIP.dat", false},
		{"empty attribute", `level=warning msg="attribute match no rule: geosite: private@ads"`, "GeoSite.dat", true},
		{"unknown proxy", `level=error msg="rules[0] [GEOSITE,cn,private] error: proxy [private] not found"`, "", false},
		{"unrelated escape", `level=error msg="rules[0] [GEOIP,private,DIRECT] error: [GeoIP] failed to decode geodata file: GeoIP.dat, base error: proto:\u000aprivate"`, "", false},
		{"missing provider", `level=error msg="rules[0] [RULE-SET,private,DIRECT] error: rule provider [private] not found"`, "", false},
		{"quoted error", `level=error msg="proxy [load GeoSite data error, list private not found] not found"`, "", false},
		{"wrong envelope", `level=info msg="load GeoSite data error, list private not found"`, "", false},
		{"warning with unrelated failure", `level=warning msg="attribute match no rule: geosite: private@ads"`, "", false},
		{"unrelated provider warning", `level=warning msg="parse classical rule [private] error: unknown rule type"`, "", true},
		{"warning plus unrelated failure", `level=warning msg="parse classical rule [GEOSITE,private] error: load GeoSite data error, list private not found"`, "", false},
		{"unrelated warning", `level=warning msg="load GeoSite data error, list private not found"`, "", true},
		{"nonfatal logged error", `level=error msg="load GeoSite data error, list private not found"`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			passes, downloads := 0, 0
			ctx := WithCandidateGeo(t.Context(), managed, func(_ context.Context, asset geodata.Asset, _ func(download.Progress)) (bool, error) {
				downloads++
				if asset.Filename != tc.file || downloads > 1 {
					t.Fatalf("unexpected repair: %s", asset.Filename)
				}
				return false, nil
			})
			parseErr := errors.New("unrelated parse error")
			err := runValidation(ctx, t.TempDir(), func(_ context.Context, out *validationOutput) error {
				passes++
				out.Write([]byte(strings.Repeat("x", 70000) + "\n"))
				for chunk := range slices.Chunk([]byte(tc.line+"\r\n"), 19) {
					out.Write(chunk)
				}
				if tc.success {
					return nil
				}
				return parseErr
			})
			if tc.file == "" {
				if passes != 1 || downloads != 0 || (tc.success && err != nil) || (!tc.success && err != parseErr) {
					t.Fatalf("unrelated error triggered repair: %d/%d, %v", passes, downloads, err)
				}
			} else if passes != 2 || downloads != 1 || err == nil || !strings.Contains(err.Error(), tc.file) || strings.Contains(err.Error(), "private") {
				t.Fatalf("expected a single repair and a safe file diagnostic, got %d/%d, %v", passes, downloads, err)
			}
		})
	}
}

func TestValidationRechecksAlternateCacheBeforeFetchingMissingCategory(t *testing.T) {
	_, _, managed, err := CandidateConfig([]byte("{}"), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, needNetwork := range []bool{false, true} {
		calls, passes := 0, 0
		ctx := WithCandidateGeo(t.Context(), managed, func(_ context.Context, asset geodata.Asset, _ func(download.Progress)) (bool, error) {
			calls++
			if asset.Kind != "geosite" {
				t.Fatalf("wrong database: %s", asset.Kind)
			}
			return calls <= 3, nil
		})
		err := runValidation(ctx, t.TempDir(), func(_ context.Context, out *validationOutput) error {
			passes++
			if calls < 3 || needNetwork && calls == 3 {
				out.Write([]byte(`level=error msg="load GeoSite data error, list missing not found"`))
				return errors.New("missing category")
			}
			return nil
		})
		if err != nil || calls != passes-1 || (calls == 4) != needNetwork {
			t.Fatalf("network=%v passes=%d calls=%d error=%v", needNetwork, passes, calls, err)
		}
	}
}

func TestValidationRepairsOnlyDamagedDATReportedByStreamingLoader(t *testing.T) {
	_, _, managed, err := CandidateConfig([]byte("{}"), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ file, prefix, space string }{
		{"GeoSite.dat", "load GeoSite data error, ", " "},
		{"GeoIP.dat", "[GeoIP] ", " "},
		{"GeoSite.dat", "load GeoSite data error, ", "\\u00a0"},
		{"GeoIP.dat", "[GeoIP] ", "\\u00a0"},
	} {
		repairs := 0
		ctx := WithCandidateGeo(t.Context(), managed, func(_ context.Context, asset geodata.Asset, _ func(download.Progress)) (bool, error) {
			repairs++
			if asset.Filename != tc.file {
				t.Fatal("repaired an unrelated library")
			}
			return false, nil
		})
		err := runValidation(ctx, t.TempDir(), func(_ context.Context, out *validationOutput) error {
			if repairs == 0 {
				out.Write([]byte(`level=error msg="rules[0] [private] error: ` + tc.prefix + "failed to decode geodata file: " + tc.file + ", base error: proto:" + tc.space + "cannot parse invalid wire-format data\"\n"))
				return errors.New("damaged database")
			}
			return nil
		})
		if repairs != 1 || err != nil {
			t.Errorf("%s separator=%q repairs=%d err=%v", tc.file, tc.space, repairs, err)
		}
	}
}

func TestValidationPreservesCoreDiagnosticAfterDamagedGeoDownload(t *testing.T) {
	_, _, managed, err := CandidateConfig([]byte("{}"), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	const line = `level=error msg="rules[0] [GEOSITE,private,DIRECT] error: load GeoSite data error, failed to decode geodata file: GeoSite.dat, base error: proto: cannot parse invalid wire-format data"`
	attempts := 0
	ctx := WithCandidateGeo(t.Context(), managed, func(_ context.Context, asset geodata.Asset, _ func(download.Progress)) (bool, error) {
		attempts++
		delete(managed, asset.Filename) // Mihomo now owns the custom transfer.
		return false, nil
	})
	err = runValidation(ctx, t.TempDir(), func(_ context.Context, out *validationOutput) error {
		out.Write([]byte(line))
		return engineValidationError(line)
	})
	var d *diag.Error
	if attempts != 1 || !errors.As(err, &d) || d.Code != "diagnostic.config.validationGeoSite" {
		t.Fatalf("custom download attempts=%d, diagnostic=%v", attempts, err)
	}
}
