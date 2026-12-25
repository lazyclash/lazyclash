package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestGeoReloadEligibility(t *testing.T) {
	a, _ := runningApp(t)
	m, _, err := a.load()
	testutil.NoError(t, err)
	status := service.Status{Active: true, State: "active", PID: 15, StartTimestampMonotonic: 1}
	_, _, live := a.paths()
	const name = "GeoSite.dat"
	old := geotest.GeoSite()
	next := bytes.ReplaceAll(old, []byte("example.com"), []byte("example.org"))
	write(t, filepath.Join(live, name), old)
	c := &geoCandidate{Data: t.TempDir(), Before: map[string]string{name: digest(old)}, After: map[string]string{name: digest(next)}}
	write(t, filepath.Join(c.Data, name), next)
	eligible := func() bool {
		return a.canReloadGeo(t.Context(), m, status, c, planGeoTransition(m.GeoSources, c))
	}
	if !eligible() {
		t.Fatal("compatible in-place transition was not allowed")
	}
	testutil.NoError(t, os.Chmod(filepath.Join(live, name), 0644))
	if eligible() {
		t.Fatal("new database would inherit public permissions")
	}
	testutil.NoError(t, os.Chmod(filepath.Join(live, name), 0600))
	m.CoreSettings.GeoAutoUpdate = "on"
	if eligible() {
		t.Fatal("the core's automatic updater may still be running")
	}
	m.CoreSettings.GeoAutoUpdate = "off"
	m.GeoScheduleAtStart = &runningGeoSchedule{Process: profileProcess(status), AutoUpdate: "on"}
	if eligible() {
		t.Fatal("the boot schedule outlives a settings change")
	}
	status.StartTimestampMonotonic++
	if !eligible() {
		t.Fatal("a different process incorrectly inherited the old schedule")
	}
	c.Before["geosite.dat"] = digest(old)
	if eligible() {
		t.Fatal("ambiguous alias accepted")
	}
	delete(c.Before, "geosite.dat")
	c.After["ASN.mmdb"] = digest(geotest.ASNMMDB())
	if eligible() {
		t.Fatal("new memory-mapped database accepted")
	}
	delete(c.After, "ASN.mmdb")
	write(t, filepath.Join(c.Data, name), bytes.ReplaceAll(next, []byte("CN"), []byte("US")))
	if eligible() {
		t.Fatal("custom DAT without the updater's required CN list accepted")
	}
}

func TestGeoLiveSwitchAndRecovery(t *testing.T) {
	for _, tc := range []struct {
		name             string
		success, restart bool
		posts            int
	}{
		{"success", true, false, 1},
		{"partial update", false, false, 2},
		{"final PUT rejected", false, false, 2},
		{"cancel after POST", false, false, 2},
		{"wrong file", false, false, 2},
		{"reverted file after publication", false, true, 1},
		{"lost update reply", false, true, 1},
		{"lost final reply", false, true, 1},
		{"failed reversal", false, true, 2},
		{"unsupported", true, true, 1},
		{"unconfirmed guard", true, true, 0},
		{"unconfirmed final sources", false, false, 2},
		{"updater skipped files", true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := runningApp(t)
			status := service.Status{State: "active", Active: true, PID: 42, StartTimestampMonotonic: 100}
			a.Service = &profileLifecycleService{Services: svc, status: status}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m, old, err := a.load()
			testutil.NoError(t, err)
			_, config, live := a.paths()
			oldConfig := read(t, config)
			nextConfig := append([]byte("# new profile\n"), oldConfig...)
			stage := t.TempDir()
			data := filepath.Join(stage, "data")
			testutil.NoError(t, os.Mkdir(data, 0700))
			c := &geoCandidate{stage: stage, Data: data, Sources: maps.Clone(m.GeoSources)}
			oldSite, oldIP := geotest.GeoSite(), geotest.GeoIP()
			newSite := bytes.ReplaceAll(oldSite, []byte("example.com"), []byte("example.org"))
			newIP := bytes.ReplaceAll(oldIP, []byte{127, 0, 0, 0}, []byte{10, 0, 0, 0})
			for _, dir := range []string{live, data} {
				write(t, filepath.Join(dir, "ASN.mmdb"), geotest.ASNMMDB())
			}
			write(t, filepath.Join(live, "GeoSite.dat"), oldSite)
			write(t, filepath.Join(live, "GeoIP.dat"), oldIP)
			write(t, filepath.Join(data, "GeoSite.dat"), newSite)
			write(t, filepath.Join(data, "GeoIP.dat"), newIP)
			c.Before, err = hashGeoFiles(ctx, live)
			testutil.NoError(t, err)
			c.After, err = hashGeoFiles(ctx, data)
			testutil.NoError(t, err)

			local := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
			defer local.CloseIdleConnections()
			urls := geodata.DefaultURLs()
			mode := m.Mode
			var endpoints []string
			var posts, committed, restored int
			journal := filepath.Join(a.Home, applyJournalName)
			base := a.HTTP.Transport
			a.HTTP.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method == http.MethodGet && req.URL.Path == "/configs" {
					cfg, err := json.Marshal(map[string]any{"mode": mode, "geox-url": map[string]string{
						"geo-ip": urls["geoip"], "geo-site": urls["geosite"], "asn": urls["asn"], "mmdb": urls["mmdb"],
					}})
					testutil.NoError(t, err)
					return proxyTestResponse(req, string(cfg)), nil
				}
				if req.Method == http.MethodGet {
					return base.RoundTrip(req)
				}
				raw := read(t, journal)
				var p pending
				testutil.NoError(t, json.Unmarshal(raw, &p))
				if p.Geo == nil || !p.Geo.BackupReady || !p.Geo.Ready || !p.HotReload || p.Reloading == nil ||
					bytes.Contains(raw, []byte("http://")) {
					t.Fatal("unsafe journal before live GEO request")
				}
				resp := proxyTestResponse(req, "")
				if req.Method == http.MethodPut {
					var body struct{ Payload string }
					testutil.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					if body.Payload == "" {
						committed++
						if tc.name != "unconfirmed final sources" {
							urls, mode = geodata.DefaultURLs(), m.Mode
						}
						if !bytes.Equal(read(t, config), nextConfig) || a.checkGeoSnapshot(t.Context(), c.After) != nil {
							t.Fatal("published a configuration before its databases")
						}
						switch tc.name {
						case "final PUT rejected", "failed reversal":
							resp.StatusCode = http.StatusBadRequest
						case "lost final reply":
							return nil, io.ErrUnexpectedEOF
						case "reverted file after publication":
							write(t, filepath.Join(live, "GeoSite.dat"), oldSite)
						}
					} else if body.Payload == string(oldConfig) {
						restored++
						urls, mode = geodata.DefaultURLs(), m.Mode
						if a.checkGeoSnapshot(t.Context(), c.Before) != nil {
							t.Fatal("restored old rules onto new databases")
						}
					} else {
						var cfg struct {
							URLs map[string]string `yaml:"geox-url"`
						}
						testutil.NoError(t, yaml.Unmarshal([]byte(body.Payload), &cfg))
						urls, mode = cfg.URLs, "rule"
						endpoints = append(endpoints, urls["geosite"])
						if tc.name == "unconfirmed guard" {
							urls["asn"] = "https://example.invalid/must-not-be-requested"
						}
						if len(urls) != 4 || !strings.Contains(body.Payload, "MATCH,REJECT") {
							t.Fatal("incomplete transition guard")
						}
					}
					return resp, nil
				}
				if req.Method != http.MethodPost || req.URL.Path != "/configs/geo" {
					t.Fatal("unexpected controller request")
				}
				if target, err := os.Readlink(filepath.Join(filepath.Dir(live), "current")); err != nil || target != geoBarrier(old) {
					t.Fatal("startup was not fenced during update")
				}
				posts++
				switch tc.name {
				case "unsupported":
					resp.StatusCode = http.StatusNotFound
					return resp, nil
				case "updater skipped files":
					return resp, nil
				case "failed reversal":
					if posts == 2 {
						resp.StatusCode = http.StatusInternalServerError
						return resp, nil
					}
				}
				for _, file := range []string{"ASN.mmdb", "GeoSite.dat", "GeoIP.dat"} {
					response, err := local.Get(urls[geoFileKind(file)])
					testutil.NoError(t, err)
					content, err := io.ReadAll(response.Body)
					response.Body.Close()
					testutil.NoError(t, err)
					if response.StatusCode != http.StatusOK {
						t.Fatal("local update source refused a known database")
					}
					if posts == 1 && file == "GeoIP.dat" && tc.name == "partial update" {
						resp.StatusCode = http.StatusInternalServerError
						return resp, nil
					}
					if posts == 1 && file == "GeoSite.dat" && tc.name == "wrong file" {
						content = oldSite
					}
					write(t, filepath.Join(live, file), content)
				}
				if tc.name == "lost update reply" {
					return nil, io.ErrUnexpectedEOF
				}
				if tc.name == "cancel after POST" && posts == 1 {
					cancel()
				}
				return resp, nil
			})
			update := generationUpdate{apply: controller.Client.Reload, reloadGeo: true}
			err = a.publishProfileGeneration(ctx, old, m, nextConfig, status, update, c)
			if (err == nil) != tc.success || posts != tc.posts {
				t.Fatalf("posts=%d, error=%v", posts, err)
			}
			if tc.restart && !slices.Equal(svc.actions, []string{"stop", "restart"}) || !tc.restart && len(svc.actions) != 0 {
				t.Fatalf("unexpected service actions: %v", svc.actions)
			}
			if !tc.restart && (tc.success && committed != 1 || !tc.success && restored != 1) {
				t.Fatalf("final reloads=%d rollback reloads=%d", committed, restored)
			}
			want := c.Before
			if tc.success {
				want = c.After
			}
			testutil.NoError(t, a.checkGeoSnapshot(t.Context(), want))
			_, target, err := a.load()
			testutil.NoError(t, err)
			if (target != old) != tc.success || !svc.active {
				t.Fatal("wrong configuration or service state")
			}
			assertMissing(t, journal)
			for _, endpoint := range endpoints {
				if response, err := local.Get(endpoint); err == nil {
					response.Body.Close()
					t.Fatal("temporary local source is still listening")
				}
			}
			if entries, err := os.ReadDir(stage); err != nil || len(entries) != 1 {
				t.Fatal("temporary snapshots were not removed")
			}
		})
	}
}
