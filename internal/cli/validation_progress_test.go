package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

type validatingService struct {
	serviceBackend
	bin string
}

func (s validatingService) Control(ctx context.Context, action string) error {
	return mihomo.Validate(ctx, s.bin, "config", "data")
}

func TestCoreStartReportsValidationDownloadOnlyOnStderr(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "engine")
	const probe = `#!/bin/sh
echo 'level=info msg="Load GeoSite rule: private-token"'
echo "level=info msg=\"Can't find MMDB, start download\""
`
	if err := os.WriteFile(bin, []byte(probe), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := serviceCommand("start", func() serviceBackend { return validatingService{bin: bin} })
	cmd.SetArgs([]string{})
	var out, stderr bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	want := commandLocale(cmd).T("profiles.validation_download", "geoip.metadb") + "\n"
	if out.Len() != 0 || stderr.String() != want {
		t.Fatalf("stdout=%q stderr=%q", out.String(), stderr.String())
	}
}

func TestValidationProgressUnknownTotal(t *testing.T) {
	var out bytes.Buffer
	d := downloadProgress{out: &out, locale: i18n.New(i18n.Chinese)}
	p := download.Progress{Stage: "geodata", Detail: "GeoSite.dat", Downloaded: 8192, BytesPerSecond: 2048, Sample: true}
	d.show(p, "download")
	if out.Len() != 0 {
		t.Fatal("redirected stderr should skip periodic updates")
	}
	d.draw(p, "", 48)
	p.BytesPerSecond = 0
	d.draw(p, "", 48)
	for _, want := range []string{"GeoSite.dat  8.0 KiB  2.0 KB/s", "GeoSite.dat  8.0 KiB  0 B/s"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q in %q", want, out.String())
		}
	}
}
