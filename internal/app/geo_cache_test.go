package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestGeoCacheSharesCompatibleContentAcrossURLsAndDefault(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	bin, _, live := a.paths()
	site := geotest.GeoSite()
	const secret = "private-access-token"
	const url = "https://example.invalid/db?token=" + secret
	const name = "GeoSite.dat"
	cache := filepath.Join(a.Home, ".geo-cache")
	path := filepath.Join(cache, name)
	cfg := func(source string) []byte {
		return []byte("geox-url: {geosite: '" + source + "'}\nrules: ['GEOSITE,cn,DIRECT']\n")
	}
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		t.Fatal("unexpected built-in download")
		return nil
	}
	// Use the real probe boundary. Only the requested custom URL may be
	// released after the shared cache has been tried.
	payload := fixtureFile(t, "site", site)
	probe := fixtureFile(t, "test-mihomo", []byte(`#!/bin/sh
if test -f "$3/GeoSite.dat"; then exit 0; fi
echo "level=info msg=\"Can't find GeoSite.dat, start download\"" >&2
if ! grep -q 'private-access-token' "$5"; then exit 1; fi
echo downloaded >> "$3/requests"
cp "`+payload+`" "$3/GeoSite.dat"
`))
	testutil.NoError(t, os.Chmod(probe, 0700))
	a.Validate = func(ctx context.Context, _, config, data string) error {
		return mihomo.Validate(ctx, probe, config, data)
	}
	check := func(raw []byte, wantRequest bool) {
		t.Helper()
		c, err := a.prepareGeoCandidate(ctx, bin, raw)
		testutil.NoError(t, err)
		defer c.Close()
		if wantRequest {
			if string(read(t, filepath.Join(c.Data, "requests"))) != "downloaded\n" {
				t.Fatal("expected exactly one custom request")
			}
		} else {
			assertMissing(t, filepath.Join(c.Data, "requests"))
		}
		if len(c.After) != 1 || c.After[name] != digest(site) {
			t.Fatal("wrong cached data")
		}
		assertMissing(t, filepath.Join(live, name))
	}
	check(cfg(url), true)
	if info, err := os.Lstat(path); err != nil || info.Mode().Perm() != 0600 || !bytes.Equal(read(t, path), site) ||
		strings.Contains(path, secret) || bytes.Contains(read(t, path+".sha256"), []byte(secret)) {
		t.Fatal("missing, public or sensitive cache entry")
	}
	check(cfg(url), false)
	check(cfg(url+"-other"), false)
	check([]byte("{}"), false)
	if cachedGeoHash(cache, name, builtinGeoSources["geosite"]) != "" {
		t.Fatal("reusing a custom file falsely marked it as a built-in download")
	}
	for _, stamp := range []time.Time{time.Now().AddDate(-1, 0, 0), time.Now().Add(time.Hour)} {
		testutil.NoError(t, os.Chtimes(path, stamp, stamp))
		check(cfg(url+"-rotated"), false)
	}
	write(t, path, []byte("corrupt"))
	check(cfg(url+"-rotated"), true)
	testutil.NoError(t, os.Remove(path))
	testutil.NoError(t, os.Symlink(fixtureFile(t, "link-target", site), path))
	check(cfg(url), true)
	check(cfg(url), false)
	files, err := os.ReadDir(cache)
	if err != nil || len(files) != 2 {
		t.Fatalf("one file and its digest expected, got %d entries: %v", len(files), err)
	}
}

func TestGeoCacheSwitchesBetweenIncompatibleVersionsOffline(t *testing.T) {
	a, _ := installedApp(t)
	_, _, live := a.paths()
	probe := fixtureFile(t, "check-category", []byte(`#!/bin/sh
site="$3/GeoSite.dat"
if test -f "$3/geosite.dat"; then site="$3/geosite.dat"; fi
if ! test -f "$site"; then
    echo "level=info msg=\"Can't find GeoSite.dat, start download\"" >&2
    exit 1
fi
for category in AA BB CC DD; do
    if grep -q "GEOSITE,$category," "$5" && ! grep -aq "$category" "$site"; then
        echo 'level=error msg="load GeoSite data error, list required not found"' >&2
        exit 1
    fi
done
`))
	testutil.NoError(t, os.Chmod(probe, 0700))
	a.Validate = func(ctx context.Context, _, config, dir string) error {
		return mihomo.Validate(ctx, probe, config, dir)
	}
	data := func(code string) []byte {
		return append(geotest.GeoSite(), bytes.ReplaceAll(geotest.GeoSite(), []byte("CN"), []byte(code))...)
	}
	// AA was installed outside the download cache. Its only copy must
	// survive the first switch, too.
	db := filepath.Join(live, "GeoSite.dat")
	write(t, filepath.Join(live, "geosite.dat"), data("AA"))
	var downloads []string
	var current string
	a.DownloadGeo = func(_ context.Context, kind, path string, _ download.Config, _ func(download.Progress)) error {
		if kind != "geosite" || current == "" {
			t.Fatalf("unexpected download of %q, previous downloads: %v", kind, downloads)
		}
		downloads = append(downloads, current)
		return os.WriteFile(path, data(current), 0600)
	}
	for _, code := range []string{"AA", "BB", "CC", "DD"} {
		current = code
		src := fixtureFile(t, code+".yaml", []byte("rules: ['GEOSITE,"+code+",DIRECT']\n"))
		_, err := a.ImportProfile(t.Context(), ProfileDraft{Name: code, Address: src})
		testutil.NoError(t, err)
	}
	if strings.Join(downloads, ",") != "BB,CC,DD" || !bytes.Equal(read(t, filepath.Join(live, "geosite.dat")), data("AA")) {
		t.Fatalf("imports changed the live file or downloaded the wrong files: %v", downloads)
	}
	current = ""
	for _, code := range []string{"DD", "AA", "BB", "CC", "AA", "DD", "CC", "BB", "AA"} {
		t.Logf("switching offline to %s", code)
		testutil.NoError(t, a.Apply(t.Context(), code))
		if !bytes.Equal(read(t, db), data(code)) {
			t.Fatalf("wrong database after applying %s", code)
		}
	}
	// Only the damaged version should need another request. Its successful
	// replacement should not leave a second copy under the same digest.
	dir := filepath.Join(a.Home, ".geo-cache")
	write(t, filepath.Join(dir, "GeoSite.dat."+digest(data("BB"))), []byte("corrupt"))
	current = "BB"
	testutil.NoError(t, a.Apply(t.Context(), current))
	current = ""
	for _, code := range []string{"CC", "DD", "AA", "BB"} {
		testutil.NoError(t, a.Apply(t.Context(), code))
		if !bytes.Equal(read(t, db), data(code)) {
			t.Fatalf("wrong database after repairing BB and applying %s", code)
		}
	}
	entries, err := os.ReadDir(dir)
	testutil.NoError(t, err)
	if len(entries) != 5 || strings.Join(downloads, ",") != "BB,CC,DD,BB" {
		t.Fatalf("want four distinct files and one source tag, got %v, downloads %v", entries, downloads)
	}
}

func TestGeoCacheReuseDoesNotWaitForUnrelatedDownload(t *testing.T) {
	a, _ := installedApp(t)
	geoDemandProbe(t, a)
	bin, _, _ := a.paths()
	dir := filepath.Join(a.Home, ".geo-cache")
	testutil.NoError(t, os.Mkdir(dir, 0700))
	site := geotest.GeoSite()
	write(t, filepath.Join(dir, "GeoSite.dat."+digest(site)), site)
	unlock, err := store.LockFile(t.Context(), a.Home, ".geo-geosite.lock")
	testutil.NoError(t, err)
	defer unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ctx = mihomo.WithValidationProgress(ctx, func(p download.Progress) {
		if p.Detail != "" {
			cancel()
			t.Error("local validation waited for another profile's download")
		}
	})
	c, err := a.prepareGeoCandidate(ctx, bin, []byte("rules: ['GEOSITE,cn,DIRECT']\n"))
	testutil.NoError(t, err)
	defer c.Close()
	if c.After["GeoSite.dat"] != digest(site) {
		t.Fatal("did not select the local file")
	}
}

func TestGeoCacheSkipsUnsafeVersions(t *testing.T) {
	a, _ := installedApp(t)
	geoDemandProbe(t, a)
	bin, _, _ := a.paths()
	dir := filepath.Join(a.Home, ".geo-cache")
	testutil.NoError(t, os.Mkdir(dir, 0700))
	site := geotest.GeoSite()
	for i, link := range []func(string, string) error{os.Symlink, os.Link} {
		raw := bytes.Repeat(site, i+2)
		outside := fixtureFile(t, "outside", raw)
		testutil.NoError(t, link(outside, filepath.Join(dir, "GeoSite.dat."+digest(raw))))
	}
	write(t, filepath.Join(dir, "GeoIP.dat."+digest(site)), site)
	write(t, filepath.Join(dir, "GeoSite.dat."+digest(site)), []byte("wrong digest"))
	downloads := 0
	a.DownloadGeo = func(_ context.Context, _ string, path string, _ download.Config, _ func(download.Progress)) error {
		downloads++
		return os.WriteFile(path, site, 0600)
	}
	for range 2 {
		c, err := a.prepareGeoCandidate(t.Context(), bin, []byte("rules: ['GEOSITE,cn,DIRECT']\n"))
		testutil.NoError(t, err)
		c.Close()
		if c.After["GeoSite.dat"] != digest(site) || downloads != 1 {
			t.Fatalf("unexpected database or download count: %v, %d", c.After, downloads)
		}
	}
}

func TestGeoCacheIgnoresUnusedFamiliesAndInvalidCustomFiles(t *testing.T) {
	a, _ := installedApp(t)
	bin, _, _ := a.paths()
	cache := filepath.Join(a.Home, ".geo-cache")
	cfg := []byte("geox-url: {geosite: 'https://example.invalid/db', geoip: 'https://example.invalid/db'}\n")
	for _, raw := range [][]byte{geotest.GeoSite(), []byte("not a database")} {
		a.Validate = func(_ context.Context, _, _, dir string) error {
			assertMissing(t, filepath.Join(dir, "GeoIP.dat"))
			assertMissing(t, filepath.Join(dir, "GeoSite.dat"))
			return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), raw, 0600)
		}
		c, err := a.prepareGeoCandidate(t.Context(), bin, cfg)
		testutil.NoError(t, err)
		c.Close()
		if !bytes.Equal(read(t, filepath.Join(cache, "GeoSite.dat")), geotest.GeoSite()) {
			t.Fatal("invalid database replaced a verified copy")
		}
		assertMissing(t, filepath.Join(cache, "GeoIP.dat"))
	}
}

func TestConcurrentGeoValidationSharesCustomDownloadAcrossURLs(t *testing.T) {
	a, _ := installedApp(t)
	bin, _, live := a.paths()
	payload := fixtureFile(t, "site", geotest.GeoSite())
	requests := filepath.Join(t.TempDir(), "requests")
	probe := fixtureFile(t, "custom-mihomo", []byte(`#!/bin/sh
if test -f "$3/GeoSite.dat"; then exit 0; fi
echo "level=info msg=\"Can't find GeoSite.dat, start download\"" >&2
if ! grep -q 'custom.invalid' "$5"; then exit 1; fi
echo request >> "`+requests+`"
cp "`+payload+`" "$3/GeoSite.dat"
`))
	testutil.NoError(t, os.Chmod(probe, 0700))
	a.Validate = func(ctx context.Context, _, config, dir string) error {
		return mihomo.Validate(ctx, probe, config, dir)
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	release := make(chan struct{})
	start := func(ctx context.Context, name string, held bool) <-chan error {
		progress, done := make(chan struct{}, 1), make(chan error, 1)
		ctx = mihomo.WithValidationProgress(ctx, func(p download.Progress) {
			if p.Detail != "GeoSite.dat" {
				return
			}
			select {
			case progress <- struct{}{}:
			default:
			}
			if held {
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
		})
		go func() {
			c, err := a.prepareGeoCandidate(ctx, bin, []byte("geox-url: {geosite: 'https://custom.invalid/"+name+"'}\n"))
			c.Close()
			done <- err
		}()
		select {
		case <-progress:
		case err := <-done:
			t.Fatalf("no transfer observed: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return done
	}
	one := start(ctx, "a", true)
	cancelCtx, cancel := context.WithCancel(ctx)
	canceled := start(cancelCtx, "cancel", false)
	cancel()
	if err := <-canceled; err != context.Canceled {
		t.Fatalf("waiter cancellation: %v", err)
	}
	two := start(ctx, "b", false)
	close(release)
	testutil.NoError(t, <-one)
	testutil.NoError(t, <-two)
	if got := string(read(t, requests)); got != "request\n" {
		t.Errorf("custom transfer count: %q", got)
	}
	assertMissing(t, filepath.Join(live, "GeoSite.dat"))
}

func TestCustomGeoValidationNeverHoldsTwoDownloadLocks(t *testing.T) {
	a, _ := installedApp(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cfg := []byte("geox-url: {geosite: 'https://custom.invalid/site', geoip: 'https://custom.invalid/ip'}\n")
	first, err := a.stageGeoCandidate(ctx, cfg)
	testutil.NoError(t, err)
	defer first.Close()
	second, err := a.stageGeoCandidate(ctx, cfg)
	testutil.NoError(t, err)
	defer second.Close()
	site, ip := geodata.Asset{Kind: "geosite", Filename: "GeoSite.dat"}, geodata.Asset{Kind: "geoip", Filename: "GeoIP.dat"}
	_, err = a.prepareCandidateAsset(ctx, first, site, nil)
	testutil.NoError(t, err)
	_, err = a.prepareCandidateAsset(ctx, second, ip, nil)
	testutil.NoError(t, err)
	waiting, done := make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := a.prepareCandidateAsset(ctx, first, ip, func(download.Progress) { close(waiting) })
		done <- err
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_, err = a.prepareCandidateAsset(ctx, second, site, nil)
	testutil.NoError(t, err)
	testutil.NoError(t, <-done)
}
