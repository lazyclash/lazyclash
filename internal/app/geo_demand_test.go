package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// A real subprocess exercises the boundary between the private -t probe and
// the application downloader. The probe cannot install files in the runtime.
func geoDemandProbe(t *testing.T, a *App) {
	t.Helper()
	bin := fixtureFile(t, "test-mihomo", []byte(`#!/bin/sh
if ! test -f "$3/GeoSite.dat"; then
    echo "level=info msg=\"Can't find GeoSite.dat, start download\"" >&2
    exit 1
fi
`))
	testutil.NoError(t, os.Chmod(bin, 0700))
	a.Validate = func(ctx context.Context, _, config, data string) error {
		return mihomo.Validate(ctx, bin, config, data)
	}
}

func TestGeoDemandReusesVerifiedFilesAcrossSources(t *testing.T) {
	a, _ := installedApp(t)
	geoDemandProbe(t, a)
	bin, _, live := a.paths()
	cfg := download.Config{Method: download.MethodAccelerated, Prefix: "https://mirror.example"}
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), cfg))
	site := geotest.GeoSite()
	count := 0
	a.DownloadGeo = func(ctx context.Context, kind, target string, got download.Config, report func(download.Progress)) error {
		count++
		if kind != "geosite" || got.Normalized() != cfg.Normalized() || filepath.Dir(target) == live {
			t.Fatalf("unexpected download %q, %+v", kind, got)
		}
		report(download.Progress{Sample: true, Detail: "private", Downloaded: 12, Total: 30, BytesPerSecond: 5})
		return os.WriteFile(target, site, 0600)
	}
	var samples []download.Progress
	ctx := mihomo.WithValidationProgress(t.Context(), func(p download.Progress) { samples = append(samples, p) })
	check := func(want int) {
		t.Helper()
		c, err := a.prepareGeoCandidate(ctx, bin, []byte("rules: ['GEOSITE,cn,DIRECT']\n"))
		testutil.NoError(t, err)
		defer c.Close()
		if count != want || c.After["GeoSite.dat"] != digest(site) || len(c.After) != 1 {
			t.Fatalf("downloads=%d want=%d candidate=%v", count, want, c.After)
		}
		assertMissing(t, filepath.Join(live, "GeoSite.dat"))
	}
	check(1)
	if len(samples) != 2 || samples[0].Method != cfg.Method || samples[0].Detail != "GeoSite.dat" ||
		samples[0].Downloaded != 12 || samples[0].Total != 30 || samples[0].BytesPerSecond != 5 || samples[1].Detail != "" {
		t.Fatalf("wrong progress: %+v", samples)
	}
	check(1)
	cache := filepath.Join(a.Home, ".geo-cache", "GeoSite.dat")
	write(t, cache, []byte("corrupt"))
	check(2)
	for _, stamp := range []time.Time{time.Now().AddDate(-1, 0, 0), time.Now().Add(time.Hour)} {
		testutil.NoError(t, os.Chtimes(cache, stamp, stamp))
		check(2) // Only the corrupt copy above should have triggered a second download.
	}
	write(t, cache+".sha256", []byte(strings.Repeat("x", 64)+digest(site)))
	check(3)
	// The core must see the same verified bytes even with a custom URL.
	custom := []byte("geox-url: {geosite: 'https://custom.invalid/site'}\n")
	shared, err := a.prepareGeoCandidate(ctx, bin, custom)
	testutil.NoError(t, err)
	defer shared.Close()
	if count != 3 || shared.After["GeoSite.dat"] != digest(site) {
		t.Fatal("custom URL did not reuse the built-in cache")
	}
	write(t, filepath.Join(live, "GeoSite.dat"), site)
	c, err := a.prepareGeoCandidate(ctx, bin, []byte("{}"))
	testutil.NoError(t, err)
	defer c.Close()
	if count != 3 || c.After["GeoSite.dat"] != digest(site) {
		t.Fatal("did not reuse the installed database")
	}
}

func TestGeoDemandRepairsRejectedCacheOnlyOnce(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	bin, _, live := a.paths()
	site := geotest.GeoSite()
	cache := filepath.Join(a.Home, ".geo-cache")
	testutil.NoError(t, os.MkdirAll(cache, 0700))
	write(t, filepath.Join(cache, "GeoSite.dat"), site)
	write(t, filepath.Join(cache, "GeoSite.dat.sha256"), []byte(builtinGeoSources["geosite"]+digest(site)))
	// The digest matches, but a newer core explicitly asks to repair the
	// old version. Model the new version with two valid DAT entries.
	probe := fixtureFile(t, "geo-repair", []byte(`#!/bin/sh
if ! test -f "$3/GeoSite.dat"; then
    echo "level=info msg=\"Can't find GeoSite.dat, start download\"" >&2
    exit 1
fi
if test "$(wc -c < "$3/GeoSite.dat")" -eq `+strconv.Itoa(len(site))+`; then
    echo 'level=warning msg="GeoSite.dat invalid, remove and download: rejected"' >&2
    exit 1
fi
`))
	testutil.NoError(t, os.Chmod(probe, 0700))
	a.Validate = func(ctx context.Context, _, config, data string) error {
		return mihomo.Validate(ctx, probe, config, data)
	}
	downloads := 0
	a.DownloadGeo = func(_ context.Context, _, path string, _ download.Config, _ func(download.Progress)) error {
		downloads++
		if downloads > 1 {
			t.Fatal("repeated network request for a repaired file")
		}
		return os.WriteFile(path, bytes.Repeat(site, 2), 0600)
	}
	for range 2 {
		c, err := a.prepareGeoCandidate(ctx, bin, []byte("rules: ['GEOSITE,cn,DIRECT']\n"))
		testutil.NoError(t, err)
		c.Close()
		assertMissing(t, filepath.Join(live, "GeoSite.dat"))
	}
	if downloads != 1 || !bytes.Equal(read(t, filepath.Join(cache, "GeoSite.dat")), bytes.Repeat(site, 2)) {
		t.Fatal("a rejected cache was not repaired and reused")
	}
}

func TestGeoDemandFailureRetryKeepsSavedSubscription(t *testing.T) {
	a, _ := installedApp(t)
	geoDemandProbe(t, a)
	_, _, live := a.paths()
	src := fixtureFile(t, "geo.yaml", []byte("rules: ['GEOSITE,cn,DIRECT']\n"))
	const secret = "https://private.example/secret"
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		return download.HTTPError(secret, 503)
	}
	saved, err := a.ImportProfile(t.Context(), ProfileDraft{Name: "geo", Address: src})
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("incorrect error: %v", err)
	}
	lib, raw, err := a.library().Load()
	testutil.NoError(t, err)
	f := lib.Profiles[saved.ID].ValidationFailure
	if f.Code != "diagnostic.config.geoHTTP" || f.Field != "GeoSite.dat" || f.Entry != 503 || bytes.Contains(raw, []byte(secret)) {
		t.Fatalf("wrong or sensitive validation failure: %+v", f)
	}
	assertMissing(t, filepath.Join(live, "GeoSite.dat"))
	testutil.NoError(t, os.Remove(src))
	testutil.NoError(t, a.SaveNetworkPreferences(t.Context(), download.Config{Method: download.MethodProxy, ProxyURL: "http://127.0.0.1:1234"}))
	a.DownloadGeo = func(_ context.Context, _ string, path string, cfg download.Config, _ func(download.Progress)) error {
		if cfg.Method != download.MethodProxy {
			t.Error("retry did not pick up the saved route")
		}
		return os.WriteFile(path, geotest.GeoSite(), 0600)
	}
	testutil.NoError(t, a.ValidateSavedProfile(t.Context(), saved.ID))
	assertMissing(t, filepath.Join(live, "GeoSite.dat"))
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		return errors.New("unexpected second download")
	}
	testutil.NoError(t, a.Apply(t.Context(), "geo"))
	if !bytes.Equal(read(t, filepath.Join(live, "GeoSite.dat")), geotest.GeoSite()) {
		t.Fatal("did not publish the previously verified bytes")
	}
}

func TestGeoDemandDiagnosticsAreRedacted(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "geoDownloadTimeout"},
		{&download.Error{Kind: "TLS certificate"}, "geoTLS"},
		{&download.Error{Kind: "DNS lookup"}, "geoDNS"},
		{&download.Error{Kind: "proxy connection"}, "geoProxy"},
		{diag.New("diagnostic.geo.seedMismatch", "private"), "geoIntegrity"},
		{errors.New("private"), "geoDownload"},
	} {
		err := geoDownloadFailure("geoip.metadb", tc.err)
		f := validationFailure(err)
		if f.Code != "diagnostic.config."+tc.want || f.Field != "geoip.metadb" || strings.Contains(err.Error(), "private") {
			t.Errorf("wrong persisted diagnostic: %+v", f)
		}
	}
}

func TestGeoInventoryReportsDeployedSourcesAndAliases(t *testing.T) {
	a, _ := installedApp(t)
	src := fixtureFile(t, "custom.yaml", []byte("geox-url: {geosite: 'https://custom.invalid/secret'}\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "custom", src))
	testutil.NoError(t, a.Apply(t.Context(), "custom"))
	_, _, live := a.paths()
	country := geotest.CountryMMDB()
	site := bytes.ReplaceAll(geotest.GeoSite(), []byte("CN"), []byte("QA"))
	write(t, filepath.Join(live, "Country.mmdb"), country)
	write(t, filepath.Join(live, "geosite.DAT"), site)
	write(t, filepath.Join(live, "GeoIP.dat"), []byte("bad"))
	files, err := a.GeoInventory(t.Context())
	testutil.NoError(t, err)
	want := []GeoFile{
		{Filename: "geoip.metadb", DefaultSource: true, Size: int64(len(country)), State: GeoReady},
		{Filename: "GeoSite.dat", DefaultSource: false, Size: int64(len(site)), State: GeoReady},
		{Filename: "GeoIP.dat", DefaultSource: true, Size: 3, State: GeoInvalid},
		{Filename: "ASN.mmdb", DefaultSource: true, State: GeoMissing},
	}
	if !slices.Equal(files, want) {
		t.Fatalf("inventory: %+v, want %+v", files, want)
	}
	testutil.NoError(t, os.Symlink("Country.mmdb", filepath.Join(live, "ASN.mmdb")))
	files, err = a.GeoInventory(t.Context())
	testutil.NoError(t, err)
	if files[3].State != GeoInvalid {
		t.Fatal("inventory followed a link")
	}
}

func TestGeoRuleFailurePreservesRunningDatabaseAndWorkingCache(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	bin, _, live := a.paths()
	old := geotest.GeoSite()
	reserve := append(bytes.Clone(old), bytes.ReplaceAll(old, []byte("CN"), []byte("US"))...)
	write(t, filepath.Join(live, "geosite.dat"), old)
	cache := filepath.Join(a.Home, ".geo-cache")
	testutil.NoError(t, os.Mkdir(cache, 0700))
	tag := digest([]byte("previous custom source")) + digest(reserve)
	write(t, filepath.Join(cache, "GeoSite.dat"), reserve)
	write(t, filepath.Join(cache, "GeoSite.dat.sha256"), []byte(tag))
	probe := fixtureFile(t, "category-check", []byte(`#!/bin/sh
echo 'level=error msg="rules[0] [GEOSITE,private,DIRECT] error: load GeoSite data error, list private not found"' >&2
exit 1
`))
	testutil.NoError(t, os.Chmod(probe, 0700))
	a.Validate = func(ctx context.Context, _, config, dir string) error {
		return mihomo.Validate(ctx, probe, config, dir)
	}
	downloads := 0
	a.DownloadGeo = func(_ context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		downloads++
		if kind != "geosite" || downloads > 1 {
			t.Fatalf("wrong or repeated download %q", kind)
		}
		return os.WriteFile(target, old, 0600)
	}
	_, err := a.prepareGeoCandidate(ctx, bin, []byte("rules: ['GEOSITE,private,DIRECT']\n"))
	if err == nil || strings.Contains(err.Error(), "private") || validationFailure(err).Code != "diagnostic.config.missingGeoSiteRule" || downloads != 1 {
		t.Fatalf("unsafe or missing failure, err=%v downloads=%d", err, downloads)
	}
	if !bytes.Equal(read(t, filepath.Join(live, "geosite.dat")), old) || !bytes.Equal(read(t, filepath.Join(cache, "GeoSite.dat")), reserve) ||
		string(read(t, filepath.Join(cache, "GeoSite.dat.sha256"))) != tag {
		t.Fatal("unusable download displaced the active or cached library")
	}
}
