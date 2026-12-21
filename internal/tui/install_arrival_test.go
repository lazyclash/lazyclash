package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func freshInstall(t *testing.T, width, height int) Model {
	t.Helper()
	m := newLogoIntroModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: height})
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	if m.arrival.phase != arrivalOpening || m.arrival.start.IsZero() || m.inlineVersionCtx == nil || m.scene.cache == nil {
		t.Fatalf("missing full-screen intro or concurrent lookup at %dx%d: %+v", width, height, m.arrival)
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	return m
}

func arrivalAt(m Model, elapsed time.Duration) Model {
	m, _ = update(m, arrivalTick{start: m.arrival.start, now: m.arrival.start.Add(elapsed)})
	return m
}

func TestInstallArrivalStartupOrder(t *testing.T) {
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		m := newLogoIntroModel(t)
		events := []tea.Msg{tea.WindowSizeMsg{Width: 120, Height: 32}, tea.ColorProfileMsg{Profile: colorprofile.TrueColor}, m.snapshotCmd(m.id, m.opCtx, true)()}
		for i, event := range order {
			m, _ = update(m, events[event])
			view := ansi.Strip(m.View().Content)
			if strings.Contains(view, "Overview") || strings.Contains(view, "Mihomo") || (i == 2) != strings.Contains(view, "▀") {
				t.Fatalf("%v: exposed dashboard or controls at event %d", order, i)
			}
		}
		if m.arrival.phase != arrivalOpening || m.logoIntro.waiting || !m.logoIntro.used || m.busy {
			t.Fatalf("wrong startup state after %v: %+v", order, m.arrival)
		}
		m.stopInlineVersionCheck()
	}
}

func TestInstallArrivalAnchorsSceneAndRevealsRealPanel(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {80, 24}, {120, 18}, {120, 32}, {160, 45}, {239, 54}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			w, h := size[0], size[1]
			m := freshInstall(t, w, h)
			hero := len(m.scene.cache.lines)
			if m.scene.cache.options.Width != w || !m.dashboardOptions().installOnly || m.targetVisible("menu") || m.targetVisible("nav.overview") {
				t.Fatal("navigation consumed scene space")
			}
			cat := findTarget(t, m, installCat)
			panel := m.inlineInstallCard(m.navigationOptions(), w).panel
			lake := strings.Split(m.arrivalScreen(), "\n")
			o := m.scene.cache.options
			o.Fade = 0
			if !slices.Equal(lake, append(sleepcat.Render(o), sleepcat.Lake(o, h-o.Height)...)) {
				t.Fatal("first frame did not open on the full landscape and reflection")
			}
			if strings.Contains(m.View().Content, "Mihomo") || !strings.Contains(m.View().Content, "▀") {
				t.Fatal("the opening should cover the entire panel")
			}
			if m.arrival.duration() != 480*time.Millisecond {
				t.Fatalf("first opening should take 480ms, got %s", m.arrival.duration())
			}
			m, _ = update(m, installSceneTick(m.scene.generation))
			before := strings.Split(m.arrivalScreen(), "\n")
			if slices.Equal(before[hero:], lake[hero:]) {
				t.Fatal("the lake was frozen")
			}
			water := themeViewCells(m)
			landed := themeViewCells(arrivalAt(m, arrivalRise))
			shown := 0
			for now := time.Duration(0); now < arrivalRise; now += 20 * time.Millisecond {
				m = arrivalAt(m, now)
				painting := m.arrivalScreen()
				assertCanvas(t, painting, w, h)
				rows := strings.Split(painting, "\n")
				if !slices.Equal(rows[:hero], before[:hero]) || findTarget(t, m, installCat) != cat {
					t.Fatal("artwork moved while the panel rose")
				}
				n := 0
				for hero+n < h && before[hero+n] == rows[hero+n] {
					n++
				}
				if h-hero-n < shown || n == 0 {
					t.Fatalf("invalid panel slice at %s: remaining=%d shown=%d", now, n, shown)
				}
				shown = h - hero - n
				if now == arrivalRise/2 && shown != (h-hero+1)/2 {
					t.Fatalf("card should be halfway up at %s, rose %d of %d rows", now, shown, h-hero)
				}
				// Only the opaque rectangle moves. Check colors as well as
				// glyphs, including exposed water to either side and below.
				frame := themeViewCells(m)
				for y := h - shown; y < h; y++ {
					dy := y - (h - shown)
					for x := range w {
						want := water.CellAt(x, y)
						if x >= panel.X && x < panel.X+panel.W && dy < panel.H {
							want = landed.CellAt(x, panel.Y+dy)
						}
						if !frame.CellAt(x, y).Equal(want) {
							t.Fatalf("wrong panel or lake pixel at (%d,%d) after %s", x, y, now)
						}
					}
				}
			}
			m = arrivalAt(m, arrivalRise)
			if shown == 0 || m.arrival.phase != arrivalCard || m.arrivalScreen() != m.screen || !m.targetVisible("setup.install") || m.View().Cursor != nil {
				t.Fatal("the final frame is not the interactive card")
			}
			assertRegions(t, m.targets, w, h)
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				m, _ = update(m, special(tea.KeyTab))
				if m.focus != id {
					t.Fatalf("Tab focused %s, want %s", m.focus, id)
				}
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			if m.focus != "setup.method" {
				t.Fatal("Shift+Tab missed the previous field")
			}
		})
	}
}

func TestInstallArrivalKeepsTheShoreAboveTheForm(t *testing.T) {
	for _, tc := range []struct{ width, height, land, lake, cat, panelWidth, below int }{
		{80, 24, 13, 0, 24, 80, 0},
		{95, 32, 21, 0, 40, 95, 0},
		{96, 30, 19, 0, 40, 96, 0},
		{96, 31, 18, 1, 40, 80, 1},
		{120, 32, 19, 1, 40, 80, 1},
		{160, 45, 25, 2, 40, 96, 3},
		{160, 54, 34, 2, 40, 96, 3}, // Growing taller alone must not double the sprites.
		{239, 54, 36, 1, 80, 96, 2},
	} {
		t.Run(fmt.Sprintf("%dx%d", tc.width, tc.height), func(t *testing.T) {
			m := freshInstall(t, tc.width, tc.height)
			start := strings.Split(m.arrivalScreen(), "\n")
			m = arrivalAt(m, arrivalRise)
			frame := m.scene.cache
			top := tc.land + tc.lake
			if frame.options.Height != tc.land || len(frame.lines) != top || findTarget(t, m, installCat).W != tc.cat {
				t.Fatalf("unexpected composition: %+v, panel at %d", frame.options, len(frame.lines))
			}
			if !slices.Equal(start[:top], strings.Split(m.screen, "\n")[:top]) {
				t.Fatal("card landing changed the landscape or its reflection")
			}
			panel := m.inlineInstallCard(m.navigationOptions(), tc.width).panel
			if panel.X != (tc.width-tc.panelWidth)/2 || panel.W != tc.panelWidth || panel.Y != top ||
				panel.Y+panel.H != tc.height-1-tc.below {
				t.Fatalf("unexpected panel bounds: %+v", panel)
			}
			rows := strings.Split(m.screen, "\n")
			if !slices.Equal(rows[panel.Y+panel.H:tc.height-1], start[panel.Y+panel.H:tc.height-1]) {
				t.Fatal("the card covered the water below it")
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				region := findTarget(t, m, id)
				key, ok := m.contentTarget(id)
				if !ok || key.X != region.X || key.Y != region.Y || region.Y < top || region.Y >= top+panel.H ||
					region.X < panel.X+2 || region.X+region.W > panel.X+panel.W-2 {
					t.Fatalf("%s not aligned with form: pointer %+v, keyboard %+v", id, region, key)
				}
			}
		})
	}
}

func TestInstallArrivalKeepsFloatingPanelThroughInstallation(t *testing.T) {
	for _, size := range [][2]int{{96, 31}, {120, 32}, {160, 45}, {239, 54}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m := arrivalAt(freshInstall(t, size[0], size[1]), arrivalRise)
			panel := m.inlineInstallCard(m.navigationOptions(), m.width).panel
			shore := m.scene.cache.options.Height
			check := func(stage string) {
				t.Helper()
				card := m.inlineInstallCard(m.navigationOptions(), m.width)
				if card.panel != panel || m.scene.cache == nil || m.scene.cache.options.Height != shore || m.scroll != 0 {
					t.Fatalf("%s moved the card or shore: got %+v, want %+v", stage, card.panel, panel)
				}
				if c := card.clock; c.label != "" {
					x, y := installTextPosition(t, ansi.Strip(m.screen), c.label)
					if x != c.x || y != c.y || x+ansi.StringWidth(c.label) != panel.X+panel.W-2 {
						t.Fatalf("%s detached the elapsed time: (%d,%d), logical %+v", stage, x, y, c)
					}
				}
			}
			button := findTarget(t, m, "setup.install")
			m, _ = update(m, tea.MouseClickMsg{X: panel.X - 1, Y: button.Y, Button: tea.MouseLeft})
			if m.busy || m.menu.IsOpen() {
				t.Fatal("the reflection activated a form control")
			}
			m, cmd := click(m, button)
			for _, stage := range []string{"resolve", "prepare"} {
				check(stage)
				if m.job != stage || !strings.Contains(ansi.Strip(m.screen), m.message) {
					t.Fatalf("missing %s progress message", stage)
				}
				m, cmd = update(m, inlineOperationMsg(t, cmd))
			}
			defer m.cancel()
			for _, stage := range []string{"download", "verify", "geodata"} {
				p := download.Progress{Stage: stage, Detail: "geoip.metadb", Total: 100, Downloaded: 25}
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
				check(stage)
			}
			s := onboardingDefaultSnapshot()
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: s,
				result: app.InstallResult{InstalledVersion: s.Version, GeoData: &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}}})
			check("result")
			m, _ = click(m, findTarget(t, m, "setup.geo-details"))
			expanded := m.inlineInstallCard(m.navigationOptions(), m.width)
			if !expanded.floating() || !strings.Contains(m.screen, "GeoSite.dat") || !strings.HasPrefix(m.screen, m.scene.cache.lines[0]+"\n") {
				t.Fatal("the file list should expand without leaving a gap above the sky")
			}
			m, _ = click(m, findTarget(t, m, "setup.geo-details"))
			check("collapsed result")
		})
	}
}

func TestInstallArrivalFallsBackForLongDiagnostic(t *testing.T) {
	m := arrivalAt(freshInstall(t, 120, 32), arrivalRise)
	m.wizard.Problem = strings.Repeat("Long diagnostic. ", 60)
	m.wizard.FailedKind = "prepare"
	m.layout()
	card := m.inlineInstallCard(m.navigationOptions(), m.width)
	if card.panel.W != m.width || !m.targetVisible("setup.resolve") {
		t.Fatalf("long error did not reclaim the width for recovery: %+v", card.panel)
	}
}

func TestInstallArrivalSkipDoesNotActivate(t *testing.T) {
	for _, event := range []string{"enter", "space", "escape", "mouse", "resize", "blur", "early-enter", "early-click"} {
		t.Run(event, func(t *testing.T) {
			m := freshInstall(t, 120, 32)
			start := m.arrival.start
			hit := findTarget(t, m, "setup.install")
			m, _ = update(m, tea.MouseMotionMsg{X: hit.X, Y: hit.Y})
			if m.hover != "" || m.arrival.phase != arrivalOpening {
				t.Fatal("hover skipped the intro")
			}
			// Early input arrives before the first animation tick.
			if !strings.HasPrefix(event, "early-") {
				m = arrivalAt(m, arrivalRise/2)
			}
			switch event {
			case "enter", "early-enter":
				m, _ = update(m, special(tea.KeyEnter))
			case "space":
				m, _ = update(m, special(tea.KeySpace))
			case "escape":
				m, _ = update(m, special(tea.KeyEscape))
			case "mouse", "early-click":
				m, _ = click(m, hit)
			case "resize":
				m, _ = update(m, tea.WindowSizeMsg{Width: 160, Height: 45})
			case "blur":
				m, _ = update(m, tea.BlurMsg{})
			}
			m, _ = update(m, arrivalTick{start: start, now: start.Add(time.Second)})
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			if m.arrival.phase != arrivalCard || m.arrivalScreen() != m.screen || m.busy || m.wizard.InstallRequested || m.focus != "setup.install" || !m.targetVisible("setup.install") {
				t.Fatalf("skip leaked into install: phase=%d focus=%s job=%s", m.arrival.phase, m.focus, m.job)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.arrival.phase != arrivalOff || m.focus != "nav.overview" || !m.targetVisible(m.focus) {
				t.Fatalf("no way back to navigation: %s", m.focus)
			}
			m, _ = update(m, key("3"))
			m, _ = update(m, key("1"))
			if m.dashboardOptions().installOnly || m.arrival.moving() {
				t.Fatal("re-entering overview replayed the intro")
			}
		})
	}
}

func TestInstallArrivalNarrowTogglesAndGeoData(t *testing.T) {
	for _, size := range [][2]int{{120, 16}, {120, 32}, {160, 45}, {239, 54}} {
		m := freshInstall(t, size[0], size[1])
		m, _ = update(m, key("M"))
		if !m.scene.simple || m.arrival.moving() {
			t.Fatal("M should leave the illustration")
		}
		m, _ = update(m, key("M"))
		if m.scene.simple || !m.targetVisible(installCat) {
			t.Fatalf("M did not restore artwork at %v", size)
		}
		m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
		_ = m.runCoreInstall()
		defer m.cancel()
		progress := func(stage string) {
			p := download.Progress{Stage: stage, Detail: "geoip.metadb", Downloaded: 20, Total: 100}
			m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
		}
		progress("verify")
		cat, sky := findTarget(t, m, installCat), findTarget(t, m, installSky)
		m, _ = update(m, key("D"))
		if !m.wizard.Details || m.targetVisible("nav.overview") {
			t.Fatal("file details changed navigation")
		}
		m, _ = update(m, key("D"))
		if m.wizard.Details {
			t.Fatal("D did not return to summary")
		}
		m.scene.frame = 9
		progress("geodata")
		if m.arrival.phase != arrivalCard || m.scene.cache.options.Frame != 9 || findTarget(t, m, installCat) != cat || findTarget(t, m, installSky) != sky {
			t.Fatalf("GeoData displaced the scene at %v", size)
		}
	}
}

func TestInstallArrivalHandoff(t *testing.T) {
	for _, action := range []string{"import", "paste", "start", "done", "plain", "small"} {
		t.Run(action, func(t *testing.T) {
			m := freshInstall(t, 120, 32)
			m = arrivalAt(m, time.Second)
			m.wizard.Step, m.focus = core.Installing, "content"
			s := onboardingDefaultSnapshot()
			m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: s, result: app.InstallResult{InstalledVersion: s.Version}})
			if !m.dashboardOptions().installOnly || m.focus != "setup.import" || m.arrival.phase != arrivalCard {
				t.Fatal("the result revealed navigation prematurely")
			}
			switch action {
			case "plain":
				m, _ = update(m, key("M"))
			case "small":
				m, _ = update(m, tea.WindowSizeMsg{Width: 65, Height: 15})
			case "done", "start":
				m.focus = "setup." + action
			}
			m, _ = update(m, special(tea.KeyEnter))
			if action == "done" || action == "plain" || action == "small" {
				if m.arrival.phase != arrivalOff {
					t.Fatal("already visible navigation slid in again")
				}
				return
			}
			if m.arrival.phase != arrivalNavigation || m.dashboardOptions().installOnly || m.View().Cursor != nil {
				t.Fatalf("invalid navigation reveal: %v", m.arrival)
			}
			if action == "start" {
				defer m.cancel()
				if !m.startingInstalledCore() || m.scene.waking {
					t.Fatal("unconfirmed start woke the cat")
				}
			} else if m.page != "profiles" || !m.profilesUI.Editing || !m.scene.firstImport {
				t.Fatal("did not immediately open the subscription input")
			}
			m = arrivalAt(m, arrivalReveal/2)
			assertCanvas(t, m.View().Content, m.width, m.height)
			if action == "paste" {
				const path = "/tmp/onboarding.yaml"
				m, _ = update(m, tea.PasteMsg{Content: path})
				if m.profilesUI.URL.Value() != path || m.View().Cursor == nil {
					t.Fatal("paste or cursor lost during handoff")
				}
			} else {
				m = arrivalAt(m, arrivalReveal)
			}
			if m.arrival.phase != arrivalOff || !m.targetVisible("nav."+m.page) || m.arrivalScreen() != m.screen {
				t.Fatal("transition did not settle on the destination")
			}
		})
	}
}

type arrivalBackend struct {
	*fakeBackend
	writes int
}

func (b *arrivalBackend) SetGuideDismissed(_ context.Context, dismissed bool) error {
	b.writes++
	b.prefs.GuideDismissed = dismissed
	return nil
}

func TestInstallArrivalOnlyPlaysFullIntroOnce(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	b := &arrivalBackend{fakeBackend: &fakeBackend{}}
	open := func() (Model, tea.Cmd) {
		m := newTestModel(t.Context(), b, "en")
		m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
		m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
		return update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	}
	m, cmd := open()
	actions := commandBatch(t, cmd)
	animation := commandBatch(t, actions[len(actions)-1])
	animation[1]()
	if b.writes != 1 || !b.prefs.GuideDismissed || b.prefs.HasRun {
		t.Fatal("expected only the presentation preference to change")
	}
	m, _ = update(m, inlineVersionMsg{ctx: m.inlineVersionCtx, err: errors.New("offline")})
	if m.arrival.moving() || !m.targetVisible("setup.resolve") {
		t.Fatal("an error was hidden behind the lake")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.arrival.moving() || m.inlineVersionCtx == nil {
		t.Fatal("retry replayed the intro")
	}
	m.stopInlineVersionCheck()
	m, cmd = open()
	if m.arrival.phase != arrivalOpening || m.arrival.duration() != arrivalRise/2 || m.inlineVersionCtx == nil ||
		m.scene.cache == nil || !m.dashboardOptions().installOnly || m.targetVisible("nav.overview") {
		t.Fatal("reopening should start a short full-screen rise alongside the version check")
	}
	actions = commandBatch(t, cmd)
	if _, ok := actions[len(actions)-1]().(arrivalTick); !ok || b.writes != 1 {
		t.Fatal("reopening should schedule only the animation tick without saving the preference again")
	}
	frame := m.scene.cache
	lake := m.arrivalScreen()
	if lake != strings.Join(frame.lines, "\n")+"\n"+strings.Join(frame.water, "\n") {
		t.Fatal("reopening should start on the full lake")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	m = arrivalAt(m, arrivalRise/4)
	if screen := m.arrivalScreen(); screen == lake || screen == m.screen || !strings.HasPrefix(screen, strings.Join(frame.lines, "\n")) {
		t.Fatal("only the card should move on the way up")
	}
	m = arrivalAt(m, arrivalRise/2)
	if m.arrival.phase != arrivalCard || !m.dashboardOptions().installOnly || !m.targetVisible("setup.install") || m.targetVisible("nav.overview") {
		t.Fatal("reopening exposed navigation before the user chose a next step")
	}
	m.wizard.Step, m.focus = core.Installing, "content"
	s := onboardingDefaultSnapshot()
	m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: s, result: app.InstallResult{InstalledVersion: s.Version}})
	if m.arrival.phase != arrivalCard || m.focus != "setup.import" {
		t.Fatal("installation success alone should not reveal navigation")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.arrival.phase != arrivalNavigation || m.page != "profiles" || m.arrival.duration() != arrivalReveal {
		t.Fatal("choosing import should reveal navigation normally")
	}
}

func TestInstallArrivalReturningSkipDoesNotInstall(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	// The snapshot may be the first read to observe the previous visit.
	b := &fakeBackend{snapshot: app.Snapshot{GuideDismissed: true}}
	m := newTestModel(t.Context(), b, "en")
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
	m, _ = update(m, tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	m, cmd := update(m, m.snapshotCmd(m.id, m.opCtx, true)())
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.arrival.phase != arrivalOpening || !m.arrival.returning {
		t.Fatal("expected the short opening")
	}
	m, _ = click(m, findTarget(t, m, "setup.install"))
	if m.arrival.phase != arrivalCard || m.busy || m.wizard.InstallRequested || m.targetVisible("nav.overview") {
		t.Fatal("click while the card was moving should only skip the animation")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.arrival.phase != arrivalOff || !m.targetVisible("nav.overview") {
		t.Fatal("Esc on the settled card should still open navigation")
	}
}

func TestInstallArrivalBypass(t *testing.T) {
	for _, reason := range []string{"installed", "saved", "has-run", "profile", "small", "wrapped", "unsupported", "failure", "late"} {
		t.Run(reason, func(t *testing.T) {
			t.Setenv("NO_COLOR", "")
			b := &fakeBackend{}
			size := tea.WindowSizeMsg{Width: 120, Height: 32}
			color := tea.ColorProfileMsg{Profile: colorprofile.TrueColor}
			switch reason {
			case "installed":
				b.snapshot.Installed = true
			case "saved":
				b.snapshot.Profiles = []string{"saved"}
			case "has-run":
				b.snapshot.HasRun = true
			case "profile":
				color.Profile = colorprofile.ANSI
			case "small":
				size.Width = 40
			case "wrapped":
				size.Width, size.Height = 46, 16
			case "unsupported":
				b.snapshot.Service.State = "unsupported"
			case "failure":
				b.snapshotErr = errors.New("unreadable")
			}
			m := newTestModel(t.Context(), b, "en")
			m, _ = update(m, color)
			m, _ = update(m, size)
			if reason == "late" {
				m, _ = update(m, key("3"))
			}
			m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)())
			if m.arrival.phase != arrivalOff || m.dashboardOptions().installOnly {
				t.Fatalf("unexpected arrival state: %+v", m.arrival)
			}
			m.stopInlineVersionCheck()
		})
	}
}
