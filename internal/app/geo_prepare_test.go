package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestOnlineInstallPreparesGeoAfterCommitAndRetainsPartialSuccess(t *testing.T) {
	a, svc := coreFixture(t)
	cfg := download.Config{Method: download.MethodAccelerated, Prefix: "https://mirror.example"}
	successful := []string{"GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}
	data := map[string][]byte{
		"geosite": geotest.GeoSite(),
		"geoip":   geotest.GeoIP(),
		"asn":     geotest.ASNMMDB(),
	}
	var calls atomic.Int32
	started := make(chan struct{})
	a.DownloadGeo = func(ctx context.Context, kind, target string, actual download.Config, report func(download.Progress)) error {
		if actual != cfg || svc.installs != 1 {
			t.Errorf("wrong route or uncommitted installation: route=%+v, installs=%d", actual, svc.installs)
		}
		if _, err := os.Stat(filepath.Join(a.Home, "install-pending.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("core install journal present during GEO download: %v", err)
		}
		if calls.Add(1) == 2 {
			close(started)
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			return errors.New("downloads did not run in parallel")
		}
		report(download.Progress{Stage: "geodata", Detail: kind, Downloaded: 15, Total: 30, Sample: true})
		if kind == "mmdb" {
			return errors.Join(context.DeadlineExceeded, errors.New("private fixture transport failure https://private.example/?token=secret"))
		}
		return os.WriteFile(target, data[kind], 0600)
	}
	plan, err := a.PrepareInstall(t.Context(), release.Info{Version: "v1.20.0", Size: 128}, "", false)
	testutil.NoError(t, err)
	var stages []string
	var samples int
	terminal := map[string]download.Progress{}
	bin, _, live := a.paths()
	installed, err := a.InstallCore(t.Context(), plan, cfg, func(p download.Progress) {
		stages = append(stages, p.Stage)
		if p.Sample {
			samples++
			if p.FileStatus != "" || p.Stage != "geodata" || geoFileKind(p.Detail) == "" {
				t.Errorf("invalid GEO sample: %+v", p)
			}
		}
		if p.FileStatus != "" {
			switch p.FileStatus {
			case download.FileStaged:
				if _, err := os.Stat(filepath.Join(live, p.Detail)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("staged file %s already in runtime: %v", p.Detail, err)
				}
			case download.FileComplete:
				if terminal[p.Detail].FileStatus != download.FileStaged ||
					!bytes.Equal(read(t, filepath.Join(live, p.Detail)), data[geoFileKind(p.Detail)]) {
					t.Errorf("%s was reported ready without staging and publication", p.Detail)
				}
			}
			terminal[p.Detail] = p
		}
	})
	if samples != len(data)+1 {
		t.Fatalf("got %d GEO samples for four transfers", samples)
	}
	if file := terminal["geoip.metadb"]; file.FileStatus != download.FileTimedOut || file.Downloaded != 15 || file.Total != 30 {
		t.Fatalf("incorrect terminal transfer samples: %+v", terminal)
	}
	for _, name := range successful {
		if terminal[name].FileStatus != download.FileComplete {
			t.Errorf("missing completed transfer for %s: %+v", name, terminal[name])
		}
	}
	result := installed.GeoData
	if err != nil || result == nil || result.Cancelled || result.Warning == "" || strings.Contains(result.Warning, "private") ||
		!slices.Equal(result.Failed, []string{"geoip.metadb"}) || !slices.Equal(result.Prepared, successful) {
		t.Fatalf("installation=%+v, GEO=%+v, error=%v", installed, result, err)
	}
	if len(stages) == 0 || slices.Index(stages, "done") != len(stages)-1 || !slices.Contains(stages, "geodata") {
		t.Fatalf("installation progress: %v", stages)
	}
	if string(read(t, bin)) != "version:v1.20.0" {
		t.Fatal("failed country download did not retain the core")
	}
	for _, name := range successful {
		if !bytes.Equal(read(t, filepath.Join(live, name)), data[geoFileKind(name)]) {
			t.Errorf("completed file %s not retained", name)
		}
	}
	assertMissing(t, filepath.Join(live, "geoip.metadb"))
	calls.Store(0)
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		calls.Add(1)
		if kind != "mmdb" {
			return errors.New("already-installed GEO file requested")
		}
		return os.WriteFile(target, geotest.CountryMMDB(), 0600)
	}
	events := map[string][]download.FileStatus{}
	retry, err := a.PrepareDefaultGeo(t.Context(), cfg, func(p download.Progress) {
		if p.FileStatus != "" {
			events[p.Detail] = append(events[p.Detail], p.FileStatus)
		}
	})
	if err != nil || !slices.Equal(retry.Present, successful) || !slices.Equal(retry.Prepared, []string{"geoip.metadb"}) {
		t.Fatalf("retry result=%+v err=%v", retry, err)
	}
	for _, name := range successful {
		if !slices.Equal(events[name], []download.FileStatus{download.FileComplete}) {
			t.Errorf("already-present file %s: %v", name, events[name])
		}
	}
	if !slices.Equal(events["geoip.metadb"], []download.FileStatus{download.FileStaged, download.FileComplete}) {
		t.Fatalf("published file events: %v", events)
	}
	again, err := a.PrepareDefaultGeo(t.Context(), cfg, nil)
	if err != nil || !slices.Equal(again.Present, []string{"geoip.metadb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}) || calls.Load() != 1 || svc.active || len(svc.actions) != 0 {
		t.Fatalf("repeat result=%+v, calls=%d, service=%+v, err=%v", again, calls.Load(), svc, err)
	}
}

func installGeoFilesWithoutSources(t *testing.T, a *App, kinds ...string) string {
	t.Helper()
	m, target, err := a.load()
	testutil.NoError(t, err)
	for _, kind := range kinds {
		delete(m.GeoSources, kind)
	}
	raw, err := json.Marshal(m)
	testutil.NoError(t, err)
	write(t, filepath.Join(a.Home, "installation", target, "manifest.json"), raw)
	_, _, live := a.paths()
	write(t, filepath.Join(live, "GeoSite.dat"), geotest.GeoSite())
	write(t, filepath.Join(live, "GeoIP.dat"), geotest.GeoIP())
	write(t, filepath.Join(live, "geoip.metadb"), geotest.CountryMMDB())
	write(t, filepath.Join(live, "ASN.mmdb"), geotest.ASNMMDB())
	return target
}

func TestPrepareDefaultGeoRecordsIdenticalVerifiedFile(t *testing.T) {
	for _, cached := range []bool{false, true} {
		source := "download"
		if cached {
			source = "verified-cache"
		}
		t.Run(source, func(t *testing.T) {
			a, svc := installedApp(t)
			old := installGeoFilesWithoutSources(t, a, "geosite")
			const name = "GeoSite.dat"
			_, _, live := a.paths()
			site := geotest.GeoSite()
			want := builtinGeoSources["geosite"]
			if cached {
				// A second spelling is also untracked and must survive in the backup.
				write(t, filepath.Join(live, "geosite.dat"), []byte("manual alias"))
				cache := filepath.Join(a.Home, ".geo-cache")
				testutil.NoError(t, os.Mkdir(cache, 0700))
				write(t, filepath.Join(cache, name), site)
				write(t, filepath.Join(cache, name+".sha256"), []byte(want+digest(site)))
			}
			var downloads atomic.Int32
			a.DownloadGeo = func(_ context.Context, kind, path string, _ download.Config, _ func(download.Progress)) error {
				downloads.Add(1)
				if cached || kind != "geosite" {
					t.Errorf("unexpected download of %s", kind)
				}
				return os.WriteFile(path, site, 0600)
			}
			first, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
			testutil.NoError(t, err)
			m, target, err := a.load()
			testutil.NoError(t, err)
			if !slices.Equal(first.Prepared, []string{name}) || target == old || m.GeoSources["geosite"] != want {
				t.Fatalf("verified source not published: %+v", first)
			}
			files, err := a.GeoInventory(t.Context())
			testutil.NoError(t, err)
			if !slices.ContainsFunc(files, func(f GeoFile) bool { return f.Filename == name && f.State == GeoReady }) {
				t.Fatalf("verified GeoSite not ready: %+v", files)
			}
			archive := filepath.Join(a.Home, "geodata-backup-"+filepath.Base(target))
			if !bytes.Equal(read(t, filepath.Join(archive, name)), site) {
				t.Fatal("original file not protected on takeover")
			}
			assertMissing(t, filepath.Join(archive, "GeoIP.dat"))
			again, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
			testutil.NoError(t, err)
			_, current, err := a.load()
			testutil.NoError(t, err)
			if !slices.Equal(again.Present, DefaultGeoFiles()) || len(again.Prepared) != 0 || current != target ||
				!cached && downloads.Load() != 1 || len(svc.actions) != 0 {
				t.Fatalf("repeat preparation: %+v, downloads=%d, service actions=%v", again, downloads.Load(), svc.actions)
			}
			if cached {
				assertMissing(t, filepath.Join(live, "geosite.dat"))
				if string(read(t, filepath.Join(archive, "geosite.dat"))) != "manual alias" {
					t.Fatal("takeover lost the original alias")
				}
				return
			}

			// A later repair replaces a managed file, keeping only the first backup.
			write(t, filepath.Join(live, name), []byte("interrupted update"))
			updated := bytes.Repeat(site, 2)
			a.DownloadGeo = func(_ context.Context, _ string, path string, _ download.Config, _ func(download.Progress)) error {
				return os.WriteFile(path, updated, 0600)
			}
			_, err = a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
			testutil.NoError(t, err)
			backups, err := filepath.Glob(filepath.Join(a.Home, "geodata-backup-*"))
			testutil.NoError(t, err)
			if !slices.Equal(backups, []string{archive}) || !bytes.Equal(read(t, filepath.Join(archive, name)), site) ||
				!bytes.Equal(read(t, filepath.Join(live, name)), updated) {
				t.Fatal("repair did not preserve exactly the original manual file")
			}
		})
	}
}

func TestPrepareDefaultGeoOnlyAdoptsCompletedFiles(t *testing.T) {
	a, _ := installedApp(t)
	installGeoFilesWithoutSources(t, a, "geosite", "geoip")
	// An equally usable custom download is not evidence of a default source.
	cache := filepath.Join(a.Home, ".geo-cache")
	testutil.NoError(t, os.Mkdir(cache, 0700))
	ip := geotest.GeoIP()
	write(t, filepath.Join(cache, "GeoIP.dat"), ip)
	write(t, filepath.Join(cache, "GeoIP.dat.sha256"), []byte(digest([]byte("custom"))+digest(ip)))
	a.DownloadGeo = func(_ context.Context, kind, path string, _ download.Config, _ func(download.Progress)) error {
		if kind == "geosite" {
			return os.WriteFile(path, geotest.GeoSite(), 0600)
		}
		if err := os.WriteFile(path, ip, 0600); err != nil {
			return err
		}
		return errors.New("checksum mismatch")
	}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
	if err == nil || !slices.Equal(result.Prepared, []string{"GeoSite.dat"}) || !slices.Equal(result.Failed, []string{"GeoIP.dat"}) {
		t.Fatalf("partial preparation: %+v, err=%v", result, err)
	}
	m, target, err := a.load()
	testutil.NoError(t, err)
	if m.GeoSources["geosite"] != builtinGeoSources["geosite"] || m.GeoSources["geoip"] != "" {
		t.Fatal("failed download changed source records for the wrong files")
	}
	assertMissing(t, filepath.Join(a.Home, "geodata-backup-"+filepath.Base(target), "GeoIP.dat"))
}

func TestPrepareDefaultGeoRejectsInvalidTaggedCache(t *testing.T) {
	a, _ := installedApp(t)
	old := installGeoFilesWithoutSources(t, a, "geosite")
	_, _, live := a.paths()
	const name = "GeoSite.dat"
	// A matching source tag and digest don't guarantee the current default
	// format requirements (in particular, a usable CN list).
	site := bytes.ReplaceAll(geotest.GeoSite(), []byte("CN"), []byte("US"))
	write(t, filepath.Join(live, name), site)
	cache := filepath.Join(a.Home, ".geo-cache")
	testutil.NoError(t, os.Mkdir(cache, 0700))
	write(t, filepath.Join(cache, name), site)
	write(t, filepath.Join(cache, name+".sha256"), []byte(builtinGeoSources["geosite"]+digest(site)))
	var attempts atomic.Int32
	a.DownloadGeo = func(_ context.Context, kind, path string, _ download.Config, _ func(download.Progress)) error {
		attempts.Add(1)
		if _, err := os.Lstat(path); kind != "geosite" || !errors.Is(err, os.ErrNotExist) {
			t.Errorf("unexpected download destination for %s: %v", kind, err)
		}
		return errors.New("offline")
	}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
	if err == nil || attempts.Load() != 1 || !slices.Equal(result.Failed, []string{name}) || len(result.Prepared) != 0 {
		t.Fatalf("invalid cache accepted: %+v, attempts=%d err=%v", result, attempts.Load(), err)
	}
	m, current, err := a.load()
	testutil.NoError(t, err)
	if current != old || m.GeoSources["geosite"] != "" || !bytes.Equal(read(t, filepath.Join(live, name)), site) {
		t.Fatal("failed cache repair took ownership of a manual file")
	}
}

func TestPrepareDefaultGeoRollsBackIdenticalTakeover(t *testing.T) {
	a, _ := installedApp(t)
	old := installGeoFilesWithoutSources(t, a, "geosite")
	site := geotest.GeoSite()
	var staged string
	a.DownloadGeo = func(_ context.Context, _ string, path string, _ download.Config, _ func(download.Progress)) error {
		staged = path
		return os.WriteFile(path, site, 0600)
	}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, func(p download.Progress) {
		if p.FileStatus == download.FileStaged {
			// Force the transaction to fail after the original has been backed up.
			if err := os.WriteFile(staged, []byte("changed after verification"), 0600); err != nil {
				t.Error(err)
			}
		}
	})
	if err == nil || len(result.Prepared) != 0 || !slices.Equal(result.Failed, []string{"GeoSite.dat"}) {
		t.Fatalf("invalid publication: %+v, err=%v", result, err)
	}
	m, current, err := a.load()
	testutil.NoError(t, err)
	_, _, live := a.paths()
	if current != old || m.GeoSources["geosite"] != "" || !bytes.Equal(read(t, filepath.Join(live, "GeoSite.dat")), site) {
		t.Fatal("failed takeover changed the generation, source record or original file")
	}
	assertMissing(t, filepath.Join(a.Home, applyJournalName))
}

func TestPrepareDefaultGeoCancellationKeepsCompletedAsset(t *testing.T) {
	a, svc := installedApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	completed := make(chan struct{})
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		if kind == "mmdb" {
			err := os.WriteFile(target, geotest.CountryMMDB(), 0600)
			close(completed)
			return err
		}
		<-completed
		cancel()
		return ctx.Err()
	}
	prepared, err := a.PrepareDefaultGeo(ctx, download.Config{}, nil)
	if !errors.Is(err, context.Canceled) || !prepared.Cancelled || prepared.Warning != "" || !slices.Equal(prepared.Prepared, []string{"geoip.metadb"}) {
		t.Fatalf("outcome=%+v, err=%v", prepared, err)
	}
	_, _, live := a.paths()
	if !bytes.Equal(read(t, filepath.Join(live, "geoip.metadb")), geotest.CountryMMDB()) || svc.active || len(svc.actions) != 0 {
		t.Fatal("completed file or stopped service intent lost")
	}
	assertMissing(t, filepath.Join(live, "GeoSite.dat"))
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestPrepareDefaultGeoRepairsAliasAndRespectsCustomSource(t *testing.T) {
	a, svc := installedApp(t)
	p := fixtureFile(t, "custom.yaml", []byte("mode: rule\ngeox-url:\n  geosite: https://example.invalid/own.dat\n  geoip: https://example.invalid/own-ip.dat\n  asn: https://example.invalid/own-asn.mmdb\nrules: ['MATCH,DIRECT']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "custom", p))
	testutil.NoError(t, a.Apply(t.Context(), "custom"))
	_, _, live := a.paths()
	write(t, filepath.Join(live, "Country.mmdb"), []byte("bad preferred alias"))
	write(t, filepath.Join(live, "geoip.metadb"), geotest.CountryMMDB())
	write(t, filepath.Join(live, "GeoSite.dat"), []byte("custom site data"))
	write(t, filepath.Join(live, "GeoIP.dat"), []byte("custom IP data"))
	write(t, filepath.Join(live, "ASN.mmdb"), geotest.ASNMMDB())
	var calls atomic.Int32
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		calls.Add(1)
		return errors.New("unexpected download")
	}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
	if err != nil || !slices.Equal(result.Prepared, []string{"geoip.metadb"}) || !slices.Equal(result.Skipped, []string{"GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}) || calls.Load() != 0 {
		t.Fatalf("alias repair = %+v, calls = %d, err = %v", result, calls.Load(), err)
	}
	assertMissing(t, filepath.Join(live, "Country.mmdb"))
	if string(read(t, filepath.Join(live, "GeoSite.dat"))) != "custom site data" ||
		string(read(t, filepath.Join(live, "GeoIP.dat"))) != "custom IP data" ||
		!bytes.Equal(read(t, filepath.Join(live, "ASN.mmdb")), geotest.ASNMMDB()) {
		t.Fatal("custom GEO data replaced")
	}
	svc.active = true
	result, err = a.PrepareDefaultGeo(t.Context(), download.Config{}, nil)
	if err == nil || !strings.Contains(result.Warning, "stop") || calls.Load() != 0 || len(svc.actions) != 0 || !svc.active {
		t.Fatalf("active service preparation=%+v, actions=%v, error=%v", result, svc.actions, err)
	}
}

func TestPrepareDefaultGeoRechecksServiceAfterDownloads(t *testing.T) {
	a, svc := installedApp(t)
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		if kind == "mmdb" {
			return os.WriteFile(target, geotest.CountryMMDB(), 0600)
		}
		return os.WriteFile(target, geotest.GeoSite(), 0600)
	}
	events := map[string][]download.FileStatus{}
	result, err := a.PrepareDefaultGeo(t.Context(), download.Config{}, func(p download.Progress) {
		if p.FileStatus != "" {
			events[p.Detail] = append(events[p.Detail], p.FileStatus)
			if len(events) == 4 {
				svc.active = true
			}
		}
	})
	if err == nil || len(result.Prepared) != 0 || len(result.Failed) != 4 || !svc.active || len(svc.actions) != 0 {
		t.Fatalf("service started during preparation: result=%+v, service=%+v, err=%v", result, svc, err)
	}
	_, _, live := a.paths()
	for _, name := range DefaultGeoFiles() {
		if !slices.Equal(events[name], []download.FileStatus{download.FileStaged, download.FileFailed}) {
			t.Errorf("%s: expected staged then failed, got %v", name, events[name])
		}
		assertMissing(t, filepath.Join(live, name))
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func TestCoreLocalInstallAndLaterReplacementsSkipGeoSeeding(t *testing.T) {
	a, _ := coreFixture(t)
	local := fixtureFile(t, "binary", []byte("version:v1.20.0"))
	var calls atomic.Int32
	a.DownloadGeo = func(context.Context, string, string, download.Config, func(download.Progress)) error {
		calls.Add(1)
		return errors.New("unexpected download")
	}
	for _, step := range []struct {
		version, local string
		reinstall      bool
	}{
		{"v1.20.0", local, false},
		{"v1.20.0", "", false},
		{"v1.20.0", "", true},
		{"v1.21.0", "", false},
	} {
		plan, err := a.PrepareInstall(t.Context(), release.Info{Version: step.version, Size: 128}, step.local, step.reinstall)
		testutil.NoError(t, err)
		result, err := a.InstallCore(t.Context(), plan, download.Config{}, nil)
		if err != nil || result.GeoData != nil || calls.Load() != 0 {
			t.Fatalf("operation %s: GEO=%+v, calls=%d, err=%v", plan.Operation, result.GeoData, calls.Load(), err)
		}
	}
}
