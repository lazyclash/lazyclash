package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func TestProgressOverwritesOneRowAndClearsBeforeResult(t *testing.T) {
	var out bytes.Buffer
	d := downloadProgress{out: &out, locale: i18n.New(i18n.Chinese)}
	d.draw(download.Progress{Stage: "download", Downloaded: 1 << 20, Total: 2 << 20, BytesPerSecond: 1 << 20}, "", 40)
	d.draw(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 8192}, "", 40)
	d.draw(download.Progress{Stage: "verify"}, strings.Repeat("校验", 30), 40)
	d.finish()
	d.finish()
	lines := strings.Split(out.String(), "\r\x1b[2K")
	if len(lines) != 5 || lines[4] != "" || !strings.Contains(lines[1], "1.0 MiB / 2.0 MiB") || !strings.Contains(lines[2], "GeoSite.dat  8.0 KiB") || !strings.HasSuffix(lines[3], "…") {
		t.Fatalf("unexpected progress %q", out.String())
	}
	for _, line := range lines {
		if strings.ContainsAny(line, "\r\n") || ansi.StringWidth(line) >= 40 {
			t.Fatalf("wrapped line %q", line)
		}
	}
}

func TestRedirectedProgressKeepsMilestonesWithoutRepainting(t *testing.T) {
	for _, client := range []bool{false, true} {
		var out bytes.Buffer
		d := downloadProgress{out: &out, locale: i18n.New(i18n.English)}
		report := d.core
		if client {
			report = d.client
		}
		// The last periodic sample may already contain the full byte count.
		p := download.Progress{Stage: "download", Total: 100, Detail: "Transfer complete"}
		writer := download.NewProgressWriter(io.Discard, time.Now().Add(-time.Second), p, report)
		if _, err := writer.Write(make([]byte, p.Total)); err != nil || out.Len() != 0 {
			t.Fatalf("logged a periodic sample: %q, %v", out.String(), err)
		}
		p.Downloaded = p.Total
		report(p)
		report(download.Progress{Stage: "verify", Detail: "Checking"})
		d.finish()
		if strings.ContainsAny(out.String(), "\r\x1b") || strings.Count(out.String(), "\n") != 2 {
			t.Fatalf("client=%v: %q", client, out.String())
		}
	}
}

func TestRedirectedProgressUnknownSize(t *testing.T) {
	var out bytes.Buffer
	d := downloadProgress{out: &out, locale: i18n.New(i18n.English)}
	for _, total := range []int64{0, -1} {
		out.Reset()
		p := download.Progress{Stage: "download", Downloaded: 1 << 20, Total: total, BytesPerSecond: 1024, Sample: true}
		d.core(p)
		p.Sample, p.Detail = false, "Release-file transfer complete"
		d.core(p)
		if got := out.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, p.Detail) || !strings.Contains(got, "1.0 MiB") {
			t.Fatalf("unknown length %d: %q", total, got)
		}
	}
}

func TestRedirectedGeoProgressReportsFileOutcomes(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		var out bytes.Buffer
		d := downloadProgress{out: &out, locale: i18n.New(lang)}
		for status, labels := range map[download.FileStatus][2]string{
			download.FileStaged:    {"Staged", "已暂存"},
			download.FileComplete:  {"Ready", "已就绪"},
			download.FileFailed:    {"Failed", "失败"},
			download.FileTimedOut:  {"Timed out", "超时"},
			download.FileCancelled: {"Cancelled", "已取消"},
			download.FileSkipped:   {"Skipped", "已跳过"},
		} {
			out.Reset()
			d.core(download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 4096, Total: 4096, FileStatus: status})
			want := labels[0]
			if lang == i18n.Chinese {
				want = labels[1]
			}
			if got := out.String(); !strings.Contains(got, "GeoSite.dat") || !strings.Contains(got, want) || strings.Count(got, "\n") != 1 {
				t.Errorf("%s %s: %q", lang, status, got)
			}
		}
	}
}
