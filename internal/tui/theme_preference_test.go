package tui

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/selfupdate"
	"github.com/nelvko/lazyclash/internal/testutil"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestSavedThemeResolvesTerminalBackgroundOnlyInAuto(t *testing.T) {
	for _, theme := range []string{prefs.ThemeLight, prefs.ThemeDark, prefs.ThemeAuto, prefs.ThemeGTAVI} {
		t.Run(theme, func(t *testing.T) {
			m := ready(&fakeBackend{prefs: prefs.Values{Theme: theme}})
			if m.theme != theme {
				t.Fatalf("loaded theme %q, want %q", m.theme, theme)
			}
			for _, tc := range []struct {
				background color.Color
				auto       string
			}{{nil, prefs.ThemeDark}, {color.White, prefs.ThemeLight}, {color.Black, prefs.ThemeDark}} {
				m, _ = update(m, tea.BackgroundColorMsg{Color: tc.background})
				want := theme
				if theme == prefs.ThemeAuto {
					want = tc.auto
				}
				if m.theme != theme || m.effectiveTheme() != want {
					t.Fatalf("preference %q resolved to %q, want %q", m.theme, m.effectiveTheme(), want)
				}
			}
		})
	}
}

func TestGTAVISidebarSelectionAndFocus(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.page, m.focus, m.hover = "settings", "nav.connections", "nav.logs"
	m.width, m.height, m.colorProfile, m.noColor = 160, 45, colorprofile.TrueColor, false
	m.layout()
	before, hits := m.View().Content, slices.Clone(m.targets)
	m.applyThemePreference(prefs.ThemeGTAVI)
	m.layout()
	cells := themeViewCells(m)
	row := findTarget(t, m, "nav.settings")
	y := row.Y + row.H/2
	if !slices.Equal(hits, m.targets) || row.H != 3 ||
		!strings.Contains(ansi.Strip(m.View().Content), "› Connections") {
		t.Fatal("GTA VI lost the independent current-page or focus marker, or moved a control")
	}
	expectThemeColor(t, "sidebar", cells.CellAt(0, 0).Style.Bg, "#100d23")
	for i, want := range []string{"#ffb578", "#ff907d", "#ff86c4"} {
		cell := cells.CellAt(0, row.Y+i)
		if cell.Content != "▌" {
			t.Fatalf("current-page rail at row %d: got %q, want a full-height half block", i, cell.Content)
		}
		expectThemeColor(t, "current page", cell.Style.Fg, want)
	}
	expectThemeColor(t, "canvas", cells.CellAt(row.W, y).Style.Bg, "#251934")
	hovered := findTarget(t, m, "nav.logs")
	expectThemeColor(t, "hovered label", cells.CellAt(hovered.W/2, hovered.Y+hovered.H/2).Style.Fg, "#fff0fa")
	m.applyThemePreference(prefs.ThemeDark)
	m.layout()
	if m.View().Content != before {
		t.Fatal("returning to Dark did not restore the original frame")
	}
}

func TestGTAVIOverviewSkyline(t *testing.T) {
	m := themeSample("overview-running")
	m.width, m.height, m.keyHints.hidden = 177, 43, true
	m.focus = "overview.card.dashboard.control.core"
	m.applyThemePreference(prefs.ThemeGTAVI)
	// The unadapted 256-colour layout has the same labels, chart and
	// targets, but retains the plain card surfaces.
	m.colorProfile = colorprofile.ANSI256
	m.layout()
	plain, targets := strings.Split(m.screen, "\n"), slices.Clone(m.targets)
	chart, ok := layout.Find(m.overviewCards(), "overview.card.dashboard.traffic.title")
	if !ok {
		t.Fatal("fixture has no traffic card")
	}
	chartY := m.viewport().Y + chart.Y
	m.colorProfile = colorprofile.TrueColor
	m.layout()
	if !slices.Equal(targets, m.targets) {
		t.Fatal("skyline changed overview controls")
	}
	painted := strings.Split(m.screen, "\n")
	if strings.Count(m.screen, "▀") <= strings.Count(strings.Join(plain, "\n"), "▀") ||
		!slices.Equal(plain[chartY:], painted[chartY:]) {
		t.Fatal("missing skyline or changed traffic chart")
	}
	text := func(row string) string { return strings.ReplaceAll(ansi.Strip(row), "▀", " ") }
	for y, row := range painted {
		if text(row) != text(plain[y]) {
			t.Fatalf("changed text or control at row %d", y)
		}
	}
	m.scroll = 3
	m.renderLayout()
	scrolled := strings.Split(m.screen, "\n")
	m.colorProfile = colorprofile.ANSI256
	m.renderLayout()
	if !slices.Equal(scrolled[chartY-3:], strings.Split(m.screen, "\n")[chartY-3:]) {
		t.Fatal("skyline scrolled into the chart")
	}
}

func TestGTAVISkylineKeepsListAndFormControls(t *testing.T) {
	for _, page := range []string{"proxies", "settings", "profiles", "connections", "rules", "logs"} {
		t.Run(page, func(t *testing.T) {
			const w, h = 177, 43
			var m Model
			switch page {
			case "proxies":
				m, _ = proxiesModel(t, w, h)
				m.hover = "node.0.2"
			case "settings":
				m = ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				m.navigate(page)
				m.hover = "settings.advanced"
			case "profiles":
				m = profileNavigationModel(w, h)
			case "connections":
				m = connectionsModel(t, &fakeBackend{})
			case "rules":
				m = rulesMouseModel(t, 60, w, h)
			case "logs":
				m = redesignedLogsModel(w, h, 60)
				defer m.stopRuntime()
			}
			m.width, m.height, m.noColor = w, h, false
			m.applyThemePreference(prefs.ThemeGTAVI)
			m.colorProfile = colorprofile.ANSI256
			m.layout()
			plain, targets := ansi.Strip(m.screen), slices.Clone(m.targets)
			m.colorProfile = colorprofile.TrueColor
			m.layout()
			painted := ansi.Strip(m.screen)
			if !slices.Equal(targets, m.targets) {
				t.Fatal("skyline moved controls")
			}
			screen := themeViewCells(m)
			if page == "connections" || page == "rules" || page == "logs" {
				if painted != plain {
					t.Fatal("background added characters to a table or log")
				}
				// Sample the same column in the empty gutter beside the rows.
				x := m.viewport().X - 1
				if screen.CellAt(x, 1).Style.Bg == screen.CellAt(x, h-8).Style.Bg {
					t.Fatal("missing vertical gradient")
				}
				return
			}
			text := func(s string) string { return strings.ReplaceAll(s, "▀", " ") }
			if strings.Count(painted, "▀") <= strings.Count(plain, "▀") || text(painted) != text(plain) {
				t.Fatal("missing skyline or changed labels")
			}
			if page == "profiles" {
				return
			}
			hit := findTarget(t, m, m.hover)
			hover := screen.CellAt(hit.X+2, hit.Y+hit.H/2).Style.Bg
			if page == "settings" {
				expectThemeColor(t, "hovered row", hover, "#100b20")
			} else {
				expectThemeColor(t, "hovered proxy", hover, "#422b50")
				node := findTarget(t, m, "node.0.0")
				expectThemeColor(t, "selected proxy", screen.CellAt(node.X+2, node.Y+node.H/2).Style.Bg, "#5a2351")
			}
		})
	}
}

func TestGTAVISunsetKeepsRatesAndStatusInPlace(t *testing.T) {
	for _, tc := range []struct {
		height                      int
		plain, mono, dim, hideHints bool
		want                        int
	}{
		{height: 32},
		{height: 39},
		{height: 39, hideHints: true, want: 8},
		{height: 40, want: 8},
		{height: 41, want: 9},
		{height: 42, want: 10},
		{height: 43, want: 11},
		{height: 43, hideHints: true, want: 11},
		{height: 52, want: 11},
		{height: 43, plain: true},
		{height: 43, mono: true},
		{height: 43, dim: true},
	} {
		o := dashboardOptions{Width: 150, Height: tc.height, Page: "settings",
			PlainButtons: tc.plain, Monochrome: tc.mono, Dim: tc.dim, HideKeyHints: tc.hideHints,
			Snapshot: settingsTestSnapshot()}
		o.Snapshot.Service.Active, o.Snapshot.Service.State = true, "active"
		g := sidebarGeometry(o, false)
		before, after := make([]string, tc.height), make([]string, tc.height)
		// Put content immediately to the right of the full-width illustration.
		body := strings.Repeat("x", o.Width-g.width)
		blank := strings.Repeat(" ", g.width) + body
		for y := range before {
			before[y], after[y] = blank, blank
		}
		o.EffectiveTheme = prefs.ThemeDark
		g.drawFooter(before, o)
		o.EffectiveTheme = prefs.ThemeGTAVI
		g.drawFooter(after, o)
		changed := 0
		for y := range before {
			if before[y] == after[y] {
				continue
			}
			if before[y] != blank || y <= g.menuY+g.height || y >= g.end-6 {
				t.Fatalf("sunset overlapped sidebar contents at row %d in %+v", y, tc)
			}
			if got := ansi.Strip(ansi.Cut(after[y], g.width, o.Width)); got != body {
				t.Fatalf("sunset changed adjacent content at row %d in %+v", y, tc)
			}
			changed++
		}
		if changed != tc.want {
			t.Errorf("sunset uses %d rows in %+v", changed, tc)
		}
	}
}

func TestGTAVIActiveSearchCursor(t *testing.T) {
	m, id := cursorSearchModel(t, "logs")
	m.colorProfile, m.noColor = colorprofile.TrueColor, false
	m, _ = clickTarget(t, m, id)
	before := m.View().Cursor
	m.applyThemePreference(prefs.ThemeGTAVI)
	after := m.View().Cursor
	if before == nil || after == nil || before.Position != after.Position || before.Shape != after.Shape {
		t.Fatalf("changing the theme moved the cursor: before=%+v after=%+v", before, after)
	}
	expectThemeColor(t, "GTA VI cursor", after.Color, "#ffb578")
	m.noColor = true
	v := m.View()
	if v.Cursor == nil || v.Cursor.Color != nil || strings.Contains(v.Content, "\x1b") {
		t.Fatal("NO_COLOR must keep the input cursor visible and uncolored")
	}
}

func TestThemeSaveFailureAndStaleResultKeepCurrentPreference(t *testing.T) {
	b := &fakeBackend{saveTheme: func(context.Context, string) error { return errors.New("disk full") }}
	m := ready(b)
	m.page = "settings"
	cmd := m.changeTheme(prefs.ThemeAuto)
	m, _ = update(m, choiceSavedMsg{id: m.id - 1, choice: themeChoice, value: prefs.ThemeLight})
	if !m.busy || m.theme != prefs.ThemeDark {
		t.Fatal("stale result finished the pending save or changed the theme")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if m.busy || m.theme != prefs.ThemeDark || !strings.Contains(m.failure, "disk full") {
		t.Fatalf("failed save left busy=%v, theme=%q, error=%q", m.busy, m.theme, m.failure)
	}
}

// TestThemePTYFixture shares only a temporary preference file across runs.
// Connection data and all actions other than saving the theme stay in memory.
func TestThemePTYFixture(t *testing.T) {
	report := ptyReportPath(t, "THEME")
	dir := filepath.Join(filepath.Dir(report), "preferences")
	store := &app.App{Home: dir, SettingsDir: dir}
	loaded, err := store.ReadPreferences(t.Context())
	testutil.NoError(t, err)
	b := newConnectionsPTYBackend()
	b.prefs, b.saveTheme = loaded, store.SaveThemePreference
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := New(ctx, b, b, ptyLanguage("THEME"))
	// Client updates normally run outside the backend. Keep U offline and
	// return a non-installable release so the real dialog can be exercised.
	m.clientUpdate.check = func(context.Context, string, download.Config) selfupdate.Result {
		return selfupdate.Result{Status: selfupdate.Newer, Latest: "v0.0.0-preview", Notes: "Offline preview · 离线预览"}
	}
	_, err = terminal.NewProgram(m, os.Stdout,
		tea.WithEnvironment(theme.ColorEnvironment(os.Environ())), tea.WithFilter(filterImageSize),
		tea.WithFPS(switchImageFPS), tea.WithoutSignalHandler()).Run()
	testutil.NoError(t, err)
	saved, err := store.ReadPreferences(t.Context())
	testutil.NoError(t, err)
	writePTYReport(t, report, map[string]string{"loaded": loaded.Theme, "saved": saved.Theme})
}
