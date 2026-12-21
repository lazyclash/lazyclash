package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
)

func readyInstallScene() Model {
	m := ready(&fakeBackend{})
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.width, m.height, m.focus = 80, 24, "setup.install"
	m.layout()
	return m
}

func TestInstallSceneResponsiveLayoutAndFallback(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{48, 16}, {60, 20}, {80, 24}, {120, 18}, {120, 32}, {160, 45}} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				m := readyInstallScene()
				m.locale = i18n.New(lang)
				m.width, m.height = size[0], size[1]
				for _, p := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
					m.colorProfile = p
					m.layout()
					art := p >= colorprofile.ANSI256 && size[0] >= 60
					if m.targetVisible(installSky) != art || m.targetVisible(installCat) != art ||
						strings.Contains(m.View().Content, "▀") != art {
						t.Fatalf("%v: unexpected illustration at %dx%d", p, size[0], size[1])
					}
					if !art && m.syncInstallScene() != nil {
						t.Fatal("hidden scene started an animation")
					}
					if !art {
						continue
					}
					for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
						click := findTarget(t, m, id)
						logical, ok := m.contentTarget(id)
						g := dashboardGeometry(m.navigationOptions())
						if !ok || logical.X+g.X != click.X || logical.Y+g.Y != click.Y || m.scroll != 0 {
							t.Fatalf("%v %s: keyboard and mouse disagree: %+v / %+v", p, id, logical, click)
						}
					}
					if hasAction(m.focusTargets(), installSky) || hasAction(m.focusTargets(), installCat) {
						t.Fatal("decorations entered the focus order")
					}
				}
			})
		}
	}
}

func TestInstallSceneUsesTheViewportAfterResize(t *testing.T) {
	m := readyInstallScene()
	for _, size := range [][2]int{{120, 32}, {239, 54}, {160, 45}, {240, 25}, {96, 56}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, hidden := range []bool{false, true} {
			m.keyHints.hidden = hidden
			m.layout()
			opts := m.navigationOptions()
			g := dashboardGeometry(opts)
			card := m.inlineInstallCard(opts, g.Width)
			if m.scene.cache == nil || m.scene.cache.options.Width != g.Width ||
				m.scene.cache.options.Height != card.panel.Y || len(card.Lines) != g.Height || m.scroll != 0 {
				t.Fatalf("%v (hints hidden=%v): illustration does not fill body %+v", size, hidden, g)
			}
			if card.width > 120 || card.width < min(119, g.Width-4) {
				t.Fatalf("%v: controls span %d columns", size, card.width)
			}
			if size == [2]int{239, 54} && !hidden {
				if card.panel.Y != 40 || findTarget(t, m, installCat).W != 80 {
					t.Fatalf("expected the full 214×40 landscape and 2x cat, got %+v", m.scene.cache.options)
				}
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				hit := findTarget(t, m, id)
				key, ok := m.contentTarget(id)
				if !ok || hit.X != key.X+g.X || hit.Y != key.Y+g.Y || hit.Y < g.Y+card.panel.Y {
					t.Fatalf("%v: misplaced %s target %+v, logical %+v", size, id, hit, key)
				}
			}
		}
	}
}

func TestInstallSceneLocalGesturesAndFiniteClock(t *testing.T) {
	m := readyInstallScene()
	m.theme = prefs.ThemeLight
	m.layout()
	if !m.scene.cache.options.Light || m.syncInstallScene() == nil {
		t.Fatal("the light theme did not open on a daytime scene")
	}
	for i := 0; i < 24; i++ {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	if m.scene.armed || m.scene.frame != 24 {
		t.Fatal("the idle animation kept polling")
	}
	order := findTarget(t, m, "setup.install")
	m, _ = click(m, findTarget(t, m, installSky))
	if m.scene.transition != 1 || !m.scene.inverted || m.scene.cache.options.Light || m.theme != prefs.ThemeLight {
		t.Fatal("sky click changed the application theme or missed the transition")
	}
	for range 3 {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModShift})
	if m.scene.transition != 6 || m.scene.inverted {
		t.Fatal("keyboard reversal restarted the transition")
	}
	m, _ = click(m, findTarget(t, m, installCat))
	if m.scene.pet != 1 || m.focus != "setup.install" || m.busy || findTarget(t, m, "setup.install") != order {
		t.Fatal("petting the cat changed installation state, focus or geometry")
	}
	for range 8 {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	if m.scene.armed || m.scene.pet != 0 || m.scene.transition != 0 || !m.scene.cache.options.Light {
		t.Fatal("gestures did not settle")
	}
	m, _ = update(m, key("s"))
	stale := installSceneTick(m.scene.generation)
	m, _ = update(m, tea.BlurMsg{})
	m, _ = update(m, stale)
	if m.scene.armed || m.scene.transition != 0 {
		t.Fatal("blur left a live animation")
	}
	m, _ = update(m, tea.FocusMsg{})
	m, _ = update(m, key("z"))
	m, _ = update(m, key("3"))
	m, _ = update(m, installSceneTick(m.scene.generation))
	if m.scene.armed || m.scene.cache != nil || m.scene.pet != 0 || m.page != "profiles" {
		t.Fatal("a late frame escaped the onboarding page")
	}
}

func TestInstallSceneControlsRespectEditorsAndReducedView(t *testing.T) {
	m := readyInstallScene()
	m.width = 120
	m.layout()
	if !strings.Contains(ansi.Strip(m.screen), "Z Pet cat") {
		t.Fatal("the keyboard gesture is missing from the wide footer")
	}
	m, _ = update(m, key("m"))
	if !m.scene.simple || m.targetVisible(installCat) || !m.targetVisible("setup.install") || strings.Contains(m.contextHelp(), "Z Pet cat") {
		t.Fatal("simple mode did not preserve the form")
	}
	m, _ = update(m, key("M"))
	if !m.targetVisible(installCat) || m.focus != "setup.install" {
		t.Fatal("could not restore scene and focus")
	}
	m.wizard.Specific, m.focus = true, "setup.version-input"
	m.wizard.Version.Focus()
	m.layout()
	if strings.Contains(m.contextHelp(), "Z Pet cat") {
		t.Fatal("input hints still suggest a cat gesture")
	}
	for _, k := range "lLsSzZdDmM" {
		m, _ = update(m, key(string(k)))
	}
	if m.wizard.Version.Value() != "lLsSzZdDmM" || m.scene.inverted || m.scene.pet != 0 || m.scene.simple {
		t.Fatal("the scene intercepted editor text")
	}
	m.noColor = true
	m.layout()
	if m.targetVisible(installCat) || strings.Contains(m.View().Content, "▀") {
		t.Fatal("NO_COLOR should suppress the scene even with an RGB terminal")
	}
}

func TestInstallSceneFollowsTransferAndDisclosure(t *testing.T) {
	m := readyInstallScene()
	m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
	_ = m.runCoreInstall()
	defer m.cancel()
	now := time.Now()
	progress := func(stage string) {
		t.Helper()
		p := download.Progress{Stage: stage, Total: 1024, Downloaded: 512, BytesPerSecond: 128}
		if stage == "geodata" {
			p.Detail = "geoip.metadb"
		}
		m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, now)}})
	}
	progress("download")
	if m.scene.phase != sleepcat.Download || !strings.Contains(ansi.Strip(m.screen), "Download speed") {
		t.Fatal("download is missing the speed chart")
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != "setup.cancel" {
		t.Fatalf("first Tab: %s", m.focus)
	}
	m, _ = update(m, special(tea.KeyTab))
	if m.focus != "setup.details" {
		t.Fatalf("second Tab: %s", m.focus)
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.wizard.Details || m.targetVisible(installCat) || !strings.Contains(m.screen, "geoip.metadb") || m.focus != "content" {
		t.Fatalf("expanded grid was not reachable, focus %s:\n%s", m.focus, ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEnd))
	if !strings.Contains(m.screen, "ASN.mmdb") {
		t.Fatal("last file was not reachable")
	}
	m, _ = update(m, key("d"))
	if m.wizard.Details || !m.targetVisible(installCat) || m.wizard.Cancelling {
		t.Fatal("disclosure changed the transfer")
	}
	m.focus = "setup.details"
	m, _ = update(m, tea.WindowSizeMsg{Width: 48, Height: 16})
	if m.focus != "content" || m.targetVisible("setup.details") {
		t.Fatal("a hidden details button retained focus")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, stage := range []string{"extract", "done", "verify", "deploy"} {
		progress(stage)
		if m.scene.phase != sleepcat.Verify || strings.Contains(ansi.Strip(m.screen), "✓ Install") {
			t.Fatalf("phase %s signaled installation prematurely", stage)
		}
	}
	progress("geodata")
	if m.scene.phase != sleepcat.Geo || !strings.Contains(ansi.Strip(m.screen), "✓ Install") {
		t.Fatal("missing core milestone in the optional file phase")
	}
	m.wizard.Step, m.wizard.Problem, m.wizard.FailedStage = core.Result, "network failure", "download"
	if got := core.ScenePhase(m.wizard); got != sleepcat.Interrupted {
		t.Fatal(got)
	}
	m.wizard.Problem = ""
	m.snapshot.ConfigReady = true
	if core.ScenePhase(m.wizard) != sleepcat.Installed || strings.Contains(ansi.Strip(m.installSteps(72, true)), "✓ Add a profile") {
		t.Fatal("a default config should neither wake the cat nor count as a subscription")
	}
}

func TestInstallSceneSeparatesGeoDataTracksWithoutMovingActions(t *testing.T) {
	rounded := regexp.MustCompile("\ue0b6[ \ue0b4]{2,}\ue0b4")
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{50, 20}, {60, 20}, {80, 24}, {120, 18}, {120, 28}, {120, 32}, {160, 45}, {239, 54}} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size[0], size[1]), func(t *testing.T) {
				m := readyInstallScene()
				m.locale = i18n.New(lang)
				m.width, m.height = size[0], size[1]
				m.switchGlyphs = switchGlyphs{left: true, right: true}
				m.wizard.Plan = app.InstallPlan{Release: testRelease(), Operation: "install"}
				_ = m.runCoreInstall()
				defer m.cancel()
				check := download.Progress{Stage: "verify"}
				m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: check, transfers: m.wizard.Transfers.Observe(check, time.Now())}})
				cat, sky := findTarget(t, m, installCat), findTarget(t, m, installSky)
				height := m.scene.cache.options.Height
				if size == [2]int{120, 32} && (height != 18 || cat.W != 40) {
					t.Fatalf("lost the full-size artwork: height=%d cat=%+v", height, cat)
				}
				checkScene := func(stage string) {
					t.Helper()
					if got := findTarget(t, m, installCat); got != cat || findTarget(t, m, installSky) != sky || m.scene.cache.options.Height != height {
						t.Fatalf("%s changed the scene from %d rows, cat %+v to %d rows, cat %+v", stage, height, cat, m.scene.cache.options.Height, got)
					}
				}
				report := func(status download.FileStatus) int {
					t.Helper()
					p := download.Progress{Stage: "geodata", Detail: "geoip.metadb", Total: 100, Downloaded: 50, FileStatus: status}
					m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
					checkScene("GeoData")
					view := ansi.Strip(m.screen)
					if !strings.Contains(view, m.tr("dashboard.setup.geoReady", 0, 4)) || !strings.Contains(view, m.tr("dashboard.sidebar.installed")) {
						t.Fatalf("missing installation status or GeoData count\n%s", view)
					}
					// The staged label may shorten geoip.metadb in a narrow column.
					_, first := installTextPosition(t, view, "GeoSite.dat")
					_, second := installTextPosition(t, view, "GeoIP.dat")
					lines := strings.Split(view, "\n")
					bars := rounded.FindAllString(lines[first]+lines[second], -1)
					if !m.targetVisible(installCat) || !m.targetVisible("setup.details") {
						t.Fatalf("missing summary content\n%s", view)
					}
					if size[1] < 24 {
						if len(bars) != 0 || second-first != 1 {
							t.Fatalf("short view lost compact spacing\n%s", view)
						}
						return 0
					}
					if len(bars) != 4 || second-first != 2 {
						t.Fatalf("overlapping GeoData tracks\n%s", view)
					}
					for _, bar := range bars[1:] {
						if ansi.StringWidth(bar) != ansi.StringWidth(bars[0]) {
							t.Fatalf("unequal track widths: %q", bars)
						}
					}
					return ansi.StringWidth(bars[0])
				}
				width := report("")
				cancel := findTarget(t, m, "setup.cancel")
				if report(download.FileStaged) != width || findTarget(t, m, "setup.cancel") != cancel {
					t.Fatal("staging changed the width or moved an action")
				}
				m.wizard.Transfers.Stopped = time.Now()
				m.layout()
				checkScene("status refresh")
				m, _ = update(m, wizardMsg{id: m.id, kind: "install", hasSnapshot: true, snapshot: onboardingDefaultSnapshot(),
					result: app.InstallResult{InstalledVersion: "v1.19.33", GeoData: &app.GeoPreparation{Prepared: app.DefaultGeoFiles()}}})
				checkScene("installed")
			})
		}
	}
}

func TestInstallSceneFollowsOnlyTheFirstProfileHandoff(t *testing.T) {
	for _, saved := range []bool{false, true} {
		m := readyInstallScene()
		m.snapshot = onboardingDefaultSnapshot()
		m.snapshot.Profiles = []string{"default"}
		if saved {
			m.snapshot.Profiles = append(m.snapshot.Profiles, "saved")
		}
		m.wizard.Inline = false
		m.completedInstall = &core.Model{Step: core.Result}
		m.focus = "setup.import"
		m.layout()
		m, _ = update(m, special(tea.KeyEnter))
		if m.page != "profiles" || m.focus != "profiles.url" || !m.inputVisible("profiles.url") || m.targetVisible(installCat) == saved {
			t.Fatalf("unexpected import page, saved=%v:\n%s", saved, ansi.Strip(m.screen))
		}
		if saved {
			continue
		}
		m, _ = update(m, tea.WindowSizeMsg{Width: 239, Height: 54})
		g := dashboardGeometry(m.dashboardOptions())
		intro := len(m.profileView().Grid(g.Width).Intro.Lines)
		if m.scene.cache == nil || m.scene.cache.options.Width != g.Width || m.scene.cache.options.Height != g.Height-intro-4 {
			t.Fatalf("first import did not use the space between the toolbar and guide, body %+v", g)
		}
		input := findTarget(t, m, "profiles.url")
		for _, letter := range "lLsSzZdDmM" {
			m, _ = update(m, key(string(letter)))
		}
		if m.profilesUI.URL.Value() != "lLsSzZdDmM" || m.scene.pet != 0 || m.scene.inverted {
			t.Fatal("scene intercepted a subscription URL")
		}
		m.snapshot.Profiles = append(m.snapshot.Profiles, "first")
		m.snapshot.ProfileDetails = profileFixtures("first")
		m.layout()
		if findTarget(t, m, "profiles.url") != input || !m.targetVisible("profile.0") || !m.targetVisible(installCat) ||
			m.scene.phase != sleepcat.Installed || !strings.Contains(ansi.Strip(m.screen), "✓ Add a profile") {
			t.Fatalf("handoff obscured a profile control or woke the cat:\n%s", ansi.Strip(m.screen))
		}
		m.navigate("overview")
		m.navigate("profiles")
		m.layout()
		if m.scene.firstImport || m.targetVisible(installCat) {
			t.Fatal("first-run artwork persisted on the normal profile page")
		}
	}
}
