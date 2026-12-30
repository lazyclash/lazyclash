package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestSubscriptionReusesFourGeoFilesFromFirstInstall(t *testing.T) {
	a, _ := coreFixture(t)
	assets := map[string][]byte{
		"geoip.metadb": geotest.CountryMMDB(),
		"GeoSite.dat":  geotest.GeoSite(),
		"GeoIP.dat":    geotest.GeoIP(),
		"ASN.mmdb":     geotest.ASNMMDB(),
	}
	a.DownloadGeo = func(_ context.Context, _, path string, _ download.Config, _ func(download.Progress)) error {
		return os.WriteFile(path, assets[filepath.Base(path)], 0600)
	}
	plan, err := a.PrepareInstall(t.Context(), release.Info{Version: "v1.20.0", Size: 128}, "", false)
	testutil.NoError(t, err)
	if _, err := a.InstallCore(t.Context(), plan, download.Config{}, nil); err != nil {
		t.Fatal(err)
	}
	_, _, live := a.paths()
	validations := 0
	a.Validate = func(_ context.Context, _, _, data string) error {
		if data == live {
			t.Fatal("subscription validated against live files")
		}
		for name, want := range assets {
			if !bytes.Equal(read(t, filepath.Join(data, name)), want) {
				t.Errorf("wrong installed bytes for %s", name)
			}
		}
		validations++
		return nil
	}
	profile := fixtureFile(t, "routing.yaml", []byte("geodata-mode: true\nrules: ['GEOSITE,cn,DIRECT', 'GEOIP,cn,DIRECT', 'IP-ASN,64512,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "geo", profile))
	if validations != 1 {
		t.Fatalf("subscription import invoked validation %d times", validations)
	}
	testutil.NoError(t, a.Apply(t.Context(), "geo"))
	if validations != 2 {
		t.Fatalf("expected one more validation when applying, got %d in total", validations)
	}
}

func TestGeoCandidateIsolatesValidationAndSharesAcrossSources(t *testing.T) {
	a, _ := installedApp(t)
	bin, _, live := a.paths()
	write(t, filepath.Join(live, "GeoIP.DAT"), []byte("same"))
	write(t, filepath.Join(live, "geosite.dat"), []byte("from A"))
	write(t, filepath.Join(live, "cache.db"), []byte("private process cache"))
	testutil.NoError(t, os.Mkdir(filepath.Join(live, "assets"), 0700))
	write(t, filepath.Join(live, "assets", "relative.yaml"), []byte("relative asset"))
	cfg := []byte("geox-url: {geoip: https://a.invalid/ip, geosite: https://b.invalid/site}\n")
	want, _, _, err := mihomo.CandidateConfig(cfg, live, nil)
	testutil.NoError(t, err)
	a.Validate = func(ctx context.Context, _, config, data string) error {
		if data == live || !bytes.Equal(read(t, config), want) {
			t.Fatalf("wrong validation paths")
		}
		if string(read(t, filepath.Join(data, "assets", "relative.yaml"))) != "relative asset" {
			t.Fatal("lost relative asset")
		}
		if string(read(t, filepath.Join(data, "GeoIP.DAT"))) != "same" {
			t.Fatal("did not reuse same source")
		}
		assertMissing(t, filepath.Join(data, "cache.db"))
		if string(read(t, filepath.Join(data, "geosite.dat"))) != "from A" {
			t.Fatal("a new address discarded the local GeoSite file")
		}
		// Model the core repairing both libraries in the isolated runtime.
		write(t, filepath.Join(data, "GeoIP.DAT"), []byte("validated ip"))
		testutil.NoError(t, os.Remove(filepath.Join(data, "geosite.dat")))
		write(t, filepath.Join(data, "GeoSite.dat"), []byte("from B"))
		return ctx.Err()
	}
	c, err := a.prepareGeoCandidate(t.Context(), bin, cfg)
	testutil.NoError(t, err)
	defer c.Close()
	if c.After["GeoSite.dat"] != digest([]byte("from B")) || c.Before["geosite.dat"] != digest([]byte("from A")) ||
		c.After["GeoIP.DAT"] != digest([]byte("validated ip")) || c.Before["GeoIP.DAT"] != digest([]byte("same")) {
		t.Fatal("incorrect candidate content hashes")
	}
	liveAfter, err := hashGeoFiles(t.Context(), live)
	if err != nil || !maps.Equal(c.Before, liveAfter) {
		t.Fatalf("validation modified running resources: %v", err)
	}
}

func TestGeoCandidateRejectsCorruptDownloadAndUnsafeLinks(t *testing.T) {
	a, _ := installedApp(t)
	bin, _, live := a.paths()
	cfg := []byte("rules: ['MATCH,DIRECT']\n")
	write(t, filepath.Join(live, "country.mmdb"), []byte("old corrupt file"))
	a.Validate = func(context.Context, string, string, string) error { return nil }
	c, err := a.prepareGeoCandidate(t.Context(), bin, cfg)
	if err != nil {
		t.Fatalf("unused corrupt MMDB blocked validation: %v", err)
	}
	if _, kept := c.After["country.mmdb"]; kept {
		t.Fatal("corrupt mmdb retained in candidate")
	}
	c.Close()
	a.Validate = func(_ context.Context, _, _, data string) error {
		assertMissing(t, filepath.Join(data, "country.mmdb"))
		write(t, filepath.Join(data, "geoip.metadb"), []byte("bad remote database"))
		return nil
	}
	if _, err := a.prepareGeoCandidate(t.Context(), bin, cfg); !errors.Is(err, errInvalidGeoMMDB) {
		t.Fatalf("should reject invalid MMDB despite successful -t: %v", err)
	}
	if string(read(t, filepath.Join(live, "country.mmdb"))) != "old corrupt file" {
		t.Fatal("live file was modified")
	}
	testutil.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "external.mmdb"), filepath.Join(live, "asset")))
	a.Validate = func(context.Context, string, string, string) error { t.Fatal("followed an unsafe link"); return nil }
	if _, err := a.prepareGeoCandidate(t.Context(), bin, cfg); err == nil {
		t.Fatal("accepted absolute link outside the runtime")
	}
	testutil.NoError(t, os.Symlink("country.mmdb", filepath.Join(live, "ASN.mmdb")))
	if _, err := hashGeoFiles(t.Context(), live); err == nil {
		t.Fatal("accepted GEO symlink")
	}
}

func TestGeoFileReadChecksLengthBoundsAndCancellation(t *testing.T) {
	data := paddedCountryMMDB(1 << 20)
	size := int64(len(data))
	r := contextReader{t.Context(), bytes.NewReader(data)}
	var hashed bytes.Buffer
	if got, err := r.readDatabase(size, &hashed); err != nil || !bytes.Equal(got, data) || !bytes.Equal(hashed.Bytes(), data) {
		t.Fatal("did not validate and hash exactly the same bytes", err)
	}
	for _, n := range []int64{size - 1, size + 1, 0} {
		r.r = bytes.NewReader(data)
		if got, err := r.readDatabase(n, io.Discard); err == nil || got != nil {
			t.Fatalf("accepted changed database of advertised size %d", n)
		}
	}
	r.r = nil // No read should be attempted for these inputs.
	if _, err := r.readDatabase(256<<20+1, io.Discard); !errors.Is(err, errInvalidGeoMMDB) {
		t.Fatal("oversized database was not rejected before allocation", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r.ctx = ctx
	if _, err := r.readDatabase(size, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled database inspection started reading", err)
	}
}

func TestOrphanedGeoCandidateCleanup(t *testing.T) {
	a, _ := installedApp(t)
	bin, _, _ := a.paths()
	c, err := a.prepareGeoCandidate(t.Context(), bin, []byte("{}"))
	testutil.NoError(t, err)
	foreign := filepath.Join(a.Home, geoStagePrefix+"foreign")
	testutil.NoError(t, os.Mkdir(foreign, 0700))
	testutil.NoError(t, a.locked(t.Context(), func() error { return nil }))
	assertMissing(t, c.stage)
	if _, err := os.Stat(foreign); err != nil {
		t.Fatal("removed unrelated directory")
	}
}

func TestGeoCandidateRejectsWrongMMDBRole(t *testing.T) {
	a, _ := installedApp(t)
	bin, _, live := a.paths()
	cfg := []byte("rules: ['GEOIP,CN,DIRECT','MATCH,REJECT']\n")
	wrong := geotest.ASNMMDB()
	write(t, filepath.Join(live, "geoip.metadb"), wrong)
	a.Validate = func(_ context.Context, _, _, data string) error {
		assertMissing(t, filepath.Join(data, "geoip.metadb"))
		// Mihomo -t succeeds when the source serves a valid ASN database as the country database.
		return os.WriteFile(filepath.Join(data, "geoip.metadb"), wrong, 0600)
	}
	if _, err := a.prepareGeoCandidate(t.Context(), bin, cfg); !errors.Is(err, errInvalidGeoMMDB) {
		t.Fatalf("accepted wrong-role source: %v", err)
	}
	if !bytes.Equal(read(t, filepath.Join(live, "geoip.metadb")), wrong) {
		t.Fatal("candidate validation changed the running database")
	}
}
