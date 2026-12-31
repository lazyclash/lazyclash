package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestGeoMaintenanceHintMatchesTheAvailableAction(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, active := range []bool{true, false} {
			s := settingsTestSnapshot()
			start, pending := "geo.action.prepare", "geo.action.cancelPreparation"
			if active {
				s.Service.Active, s.Service.State = true, "active"
				start, pending = "geo.action.update", "geo.action.stopWaiting"
			}
			m := ready(&fakeBackend{snapshot: s})
			directionCleanup(t, &m)
			m.page, m.settings.Tab, m.focus = "settings", settings.Resources, settings.GeoID
			m.width, m.height, m.locale = 120, 32, i18n.New(language)
			m.revealContentFocus()
			m.layout()
			check := func(key string) {
				t.Helper()
				rows := strings.Split(ansi.Strip(m.screen), "\n")
				if !m.targetVisible(settings.GeoID) || !strings.Contains(rows[len(rows)-1], "Enter "+m.tr(key)) {
					t.Fatalf("expected GeoData action %q in the footer:\n%s", key, ansi.Strip(m.screen))
				}
			}
			check(start)
			m, _ = update(m, special(tea.KeyEnter))
			check(pending)
			m, _ = update(m, special(tea.KeyEnter))
			if m.opCtx.Err() == nil {
				t.Fatal("second activation should cancel the pending request")
			}
			m.notification.operation.Key = "refresh"
			if got := m.contextHelp(); got != m.tr("navigation.hints.busy") {
				t.Fatalf("unrelated work exposed a GeoData action: %q", got)
			}
		}
	}
}

func TestGeoMaintenanceUsesServiceStateAndSupportsStoppingTheWait(t *testing.T) {
	for _, running := range []bool{false, true} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		network := download.Config{Method: download.MethodAccelerated, Prefix: "https://example.invalid/"}
		b.prefs.Network = network
		b.snapshot.Service.Active = running
		if running {
			b.snapshot.Service.State = "active"
		}
		stops, updates := 0, 0
		b.prepareGeo = func(_ context.Context, cfg download.Config, _ func(download.Progress)) (app.GeoPreparation, error) {
			stops++
			if cfg != network.Normalized() {
				t.Fatalf("download method changed: %+v", cfg)
			}
			return app.GeoPreparation{Present: []string{"GeoSite.dat"}}, nil
		}
		b.updateGeo = func(ctx context.Context) error {
			updates++
			if err := ctx.Err(); err != nil {
				return diag.New("diagnostic.geo.updateWaitStopped", "stopped waiting for the GEO update, Mihomo may continue updating: %w", err)
			}
			return nil
		}
		m := ready(b)
		m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settings.Resources, settings.GeoID, 150, 46
		m.layout()
		m, run := clickTarget(t, m, settings.GeoID)
		if !m.busy || run == nil {
			t.Fatal("resource page did not start an action")
		}
		if running {
			if !strings.Contains(m.screen, m.tr("geo.action.stopWaiting")) {
				t.Fatal("running check did not expose Stop waiting")
			}
			m, _ = update(m, key("enter"))
			if m.opCtx.Err() == nil {
				t.Fatal("keyboard action did not cancel the request context")
			}
		}
		m, _ = update(m, inlineOperationMsg(t, run))
		if len(m.notification.Items) == 0 || m.notification.Items[len(m.notification.Items)-1].Silent {
			t.Fatal("GeoData completion was hidden from the resource page")
		}
		if running {
			if updates != 1 || stops != 0 || !strings.Contains(m.message, m.tr("geo.result.stoppedWaiting")) {
				t.Fatalf("incorrect active update result: updates=%d prepares=%d message=%q", updates, stops, m.message)
			}
		} else if stops != 1 || updates != 0 || !strings.Contains(m.message, "GeoSite.dat") {
			t.Fatalf("incorrect stopped result: updates=%d prepares=%d message=%q", updates, stops, m.message)
		}
	}
}

func TestGeoManagerShowsSourcesAndRespectsServiceState(t *testing.T) {
	for _, running := range []bool{false, true} {
		b := &fakeBackend{snapshot: settingsTestSnapshot()}
		b.snapshot.Service.Active = running
		if running {
			b.snapshot.Service.State = "active"
		}
		b.geoInventory = func(ctx context.Context) ([]app.GeoFile, error) {
			return []app.GeoFile{
				{Filename: "geoip.metadb", DefaultSource: true, State: app.GeoMissing},
				{Filename: "GeoSite.dat", Size: 4 << 20, State: app.GeoReady},
				{Filename: "GeoIP.dat", DefaultSource: true, State: app.GeoInvalid},
				{Filename: "ASN.mmdb", DefaultSource: true, State: app.GeoUntracked},
			}, ctx.Err()
		}
		var ran bool
		b.updateGeo = func(ctx context.Context) error {
			if !running {
				t.Fatal("asked a stopped service to update")
			}
			ran = true
			return ctx.Err()
		}
		b.prepareGeo = func(ctx context.Context, cfg download.Config, p func(download.Progress)) (app.GeoPreparation, error) {
			if running || p == nil {
				t.Fatal("invalid prepare action")
			}
			ran = true
			p(download.Progress{Detail: "geoip.metadb", Total: 4096, Downloaded: 1024, BytesPerSecond: 512})
			return app.GeoPreparation{Prepared: []string{"geoip.metadb"}}, ctx.Err()
		}
		m := ready(b)
		directionCleanup(t, &m)
		m.width, m.height = 120, 32
		m.page, m.settings.Tab = "settings", settings.Resources
		focusControl(&m, settings.GeoManagerID)
		m, read := clickTarget(t, m, settings.GeoManagerID)
		if m.form != geoForm || m.targetVisible("geo.run") {
			t.Fatal("inventory should open before preparing files")
		}
		before := findTarget(t, m, "geo.close")
		for _, name := range app.DefaultGeoFiles() {
			if !strings.Contains(ansi.Strip(m.screen), name) {
				t.Fatalf("first inventory frame omitted %s", name)
			}
		}
		if strings.Contains(ansi.Strip(m.screen), m.tr("geo.state.missing")) {
			t.Fatal("the form reported a missing database before checking the inventory")
		}
		m, _ = update(m, inlineOperationMsg(t, read))
		if after := findTarget(t, m, "geo.close"); after != before {
			t.Fatal("reading the catalog moved the dialog footer")
		}
		for _, lang := range []string{i18n.English, i18n.Chinese} {
			m.locale = i18n.New(lang)
			for _, size := range [][2]int{{40, 16}, {52, 24}, {80, 24}, {120, 32}, {160, 45}} {
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				assertScreen(t, m, size[0], size[1])
				plain := ansi.Strip(m.screen)
				for _, want := range []string{m.tr("geo.title"), "GeoSite.dat", "geoip.metadb", "GeoIP.dat", "ASN.mmdb", m.tr("geo.source.default"), m.tr("geo.source.custom")} {
					if !strings.Contains(plain, want) {
						t.Fatalf("missing %q at %v: %s", want, size, plain)
					}
				}
				if m.targetVisible("geo.method") == running || !m.targetVisible("geo.run") {
					t.Fatalf("incorrect controls for active=%t at %v", running, size)
				}
			}
		}
		if !running {
			m, _ = clickTarget(t, m, "geo.method")
			if !m.downloads.Open {
				t.Fatal("missing download editor")
			}
			m, _ = update(m, special(tea.KeyEsc))
			if m.form != geoForm || m.downloads.Open {
				t.Fatal("closing route editor discarded the manager")
			}
		}
		m, run := clickTarget(t, m, "geo.run")
		if !m.busy || m.targetVisible("geo.method") || m.targetVisible("geo.close") {
			t.Fatal("incorrect controls during update")
		}
		result := inlineOperationMsg(t, run)
		m.layout()
		if !running && (!strings.Contains(ansi.Strip(m.screen), "25%") || !strings.Contains(ansi.Strip(m.screen), "512 B/s")) {
			t.Fatalf("no transfer progress: %s", ansi.Strip(m.screen))
		}
		m, _ = update(m, result)
		if !ran || m.busy || m.geo.readCancel == nil {
			t.Fatal("inventory was not refreshed after action")
		}
		m, _ = update(m, special(tea.KeyEsc))
		if m.form != "" || m.geo != nil || m.focus != settings.GeoManagerID {
			t.Fatal("did not restore GEO manager focus")
		}
	}
}

func TestGeoManagerDiscardsLateReadsAndHiddenActions(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.settings.Tab = "settings", settings.Resources
	first := m.openGeoManager()
	m.geoAction("geo.close")
	second := m.openGeoManager()
	m, _ = update(m, first())
	if m.geo.readCancel == nil || m.geo.err != nil {
		t.Fatal("stale read changed new dialog")
	}
	m, _ = update(m, second())
	m, _ = update(m, tea.WindowSizeMsg{Width: 28, Height: 10})
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.targetVisible("geo.run") {
		t.Fatal("invisible button started a download")
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.geo != nil {
		t.Fatal("could not exit small dialog")
	}
}

func TestActiveGeoPreservesWatchedSettings(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		stop, changed, stale, refresh, offline bool
		reads                                  int
	}{
		{name: "completed"},
		{name: "stop waiting", stop: true},
		{name: "service changed", changed: true, reads: 1},
		{name: "stale snapshot", stale: true, reads: 1},
		{name: "interrupted refresh", refresh: true, reads: 1},
		{name: "no watcher", offline: true, reads: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &actionRefreshProbe{fakeBackend: &fakeBackend{snapshot: settingsTestSnapshot()}}
			b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
			b.updateGeo = func(ctx context.Context) error {
				if tc.changed {
					return diag.New("diagnostic.geo.updateCoreChanged", "the managed service changed during the GEO update")
				}
				if ctx.Err() != nil {
					return diag.New("diagnostic.geo.updateWaitStopped", "stopped waiting for the GEO update: %w", ctx.Err())
				}
				return nil
			}
			m := ready(b.fakeBackend)
			directionCleanup(t, &m)
			m.backend = b
			m.page, m.settings.Tab, m.focus = "settings", settings.Resources, settings.GeoID
			if tc.offline {
				m.stopRuntime()
			}
			if tc.stale {
				m.snapshotStale = true
			}
			if tc.refresh {
				m.refreshCoreStatus()
				defer m.stopCoreStatus()
			}
			if tc.reads == 0 {
				b.snapshotErr = context.DeadlineExceeded
			}
			run := m.manageGeo()
			if tc.stop {
				m.manageGeo()
			}
			m, _ = update(m, inlineOperationMsg(t, run))
			if m.busy || b.snapshots != tc.reads || m.snapshotStale || m.snapshot.Service.State != "active" {
				t.Fatalf("busy=%t reads=%d stale=%t state=%q", m.busy, b.snapshots, m.snapshotStale, m.snapshot.Service.State)
			}
			switch {
			case tc.changed:
				if m.failure == "" {
					t.Fatal("service change hidden")
				}
			case tc.stop:
				if !strings.Contains(m.message, m.tr("geo.result.stoppedWaiting")) {
					t.Fatal("failed to distinguish cancellation from success")
				}
			default:
				if m.failure != "" || !strings.Contains(m.message, m.tr("geo.result.checked")) {
					t.Fatalf("success=%q failure=%q", m.message, m.failure)
				}
			}
		})
	}
}
