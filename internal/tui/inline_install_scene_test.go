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
					view := ansi.Strip(m.View().Content)
					if m.targetVisible(installSky) || m.targetVisible(installCat) || strings.Contains(view, "▀") ||
						strings.Contains(view, "(-.-)") || m.syncInstallScene() != nil || m.scene.cache != nil {
						t.Fatalf("%v: installation retained decorative controls at %dx%d", p, size[0], size[1])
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
	for _, size := range [][2]int{{120, 32}, {239, 54}, {160, 45}, {240, 25}, {96, 56}, {136, 45}, {137, 37}, {137, 38}, {120, 32}} {
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, hidden := range []bool{false, true} {
			m.keyHints.hidden = hidden
			m.layout()
			opts := m.navigationOptions()
			g := dashboardGeometry(opts)
			card := m.inlineInstallCard(opts, g.Width)
			if m.scene.cache != nil || m.scene.armed || m.scroll != 0 {
				t.Fatalf("%v (hints hidden=%v): resize started an animation or hid controls", size, hidden)
			}
			// The sidebar consumes 25 columns including its margins. Hiding
			// the keyboard hints gives the body one more row at the boundary.
			wide := size[0] >= 137 && (size[1] >= 38 || size[1] == 37 && hidden)
			if card.Floating() != wide || strings.Contains(m.screen, m.tr("dashboard.setup.environment")) != wide {
				t.Fatalf("%v (hints hidden=%v): unexpected overview layout: %+v", size, hidden, card.Panel)
			}
			if wide {
				if !g.Sidebar || card.Panel.X != (g.Width-card.Panel.W)/2 || card.Panel.Y != (g.Height-card.Panel.H)/3 {
					t.Fatalf("%v: misplaced two-column panel %+v in %+v", size, card.Panel, g)
				}
			} else if width := card.Panel.W - 2*core.PanelInset(card.Panel.W); width > 120 || width < min(119, g.Width-4) {
				t.Fatalf("%v: controls span %d columns", size, width)
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.install"} {
				hit := findTarget(t, m, id)
				key, ok := m.contentTarget(id)
				if !ok || hit.X != key.X+g.X || hit.Y != key.Y+g.Y || hit.Y < g.Y+card.Panel.Y {
					t.Fatalf("%v: misplaced %s target %+v, logical %+v", size, id, hit, key)
				}
			}
		}
	}
}

func TestInstallSceneSidebarKeepsActionsInForm(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			m := freshInstall(t, 177, 43)
			m.locale = i18n.New(lang)
			m.downloads.Saved = m.downloads.Saved.WithMethod(download.MethodAccelerated)
			m.downloads.Reset()
			m, _ = update(m, special(tea.KeyEscape), key("3"), key("1"))
			screen := ansi.Strip(m.screen)
			if !m.targetVisible("nav.overview") || strings.Count(screen, logo) != 1 {
				t.Fatalf("returning to overview lost the sidebar or repeated its wordmark:\n%s", screen)
			}
			left, _ := installTextPosition(t, screen, m.tr("dashboard.setup.coreTitle"))
			side, _ := installTextPosition(t, screen, m.tr("dashboard.setup.environment"))
			profileX, _ := installTextPosition(t, screen, m.tr("dashboard.setup.profilesTitle"))
			if side <= m.width/2 || side != profileX {
				t.Fatalf("misaligned overview guidance:\n%s", screen)
			}
			for _, id := range []string{"setup.version", "setup.method", "setup.prefix", "setup.install"} {
				hit := findTarget(t, m, id)
				if hit.X < left || hit.X+hit.W > side {
					t.Fatalf("%s escaped the form: %+v", id, hit)
				}
			}
			button := findTarget(t, m, "setup.install")
			if button.Y <= findTarget(t, m, "setup.prefix").Y {
				t.Fatal("the install button should follow the acceleration URL")
			}
			m, _ = click(m, button)
			defer m.cancel()
			if !m.wizard.InstallRequested || m.job != "resolve" {
				t.Fatalf("clicking the visible action did not start resolution: %s", m.job)
			}
		})
	}
}

func TestFirstImportLocalGesturesAndFiniteClock(t *testing.T) {
	m := readyInstallScene()
	m.theme = prefs.ThemeLight
	m.snapshot = onboardingDefaultSnapshot()
	m.wizard.Inline = false
	m.completedInstall = &core.Model{Step: core.Result}
	m.focus = "setup.import"
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	if m.scene.cache == nil || !m.scene.cache.options.Light || !m.scene.armed {
		t.Fatal("the light theme did not open on a daytime scene")
	}
	for range 24 {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	if m.scene.armed || m.scene.frame != 24 {
		t.Fatal("the idle animation kept polling")
	}
	order := findTarget(t, m, "profiles.url")
	m, _ = clickTarget(t, m, installSky)
	if m.scene.transition != 1 || !m.scene.inverted || m.scene.cache.options.Light || m.theme != prefs.ThemeLight {
		t.Fatal("sky click changed the application theme or missed the transition")
	}
	for range 3 {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	m, _ = clickTarget(t, m, installSky)
	if m.scene.transition != 6 || m.scene.inverted {
		t.Fatal("reversal restarted the transition")
	}
	m, _ = clickTarget(t, m, installCat)
	if m.scene.pet != 1 || m.focus != "profiles.url" || m.busy || findTarget(t, m, "profiles.url") != order {
		t.Fatal("petting the cat changed import state, focus or geometry")
	}
	for range 8 {
		m, _ = update(m, installSceneTick(m.scene.generation))
	}
	if m.scene.armed || m.scene.pet != 0 || m.scene.transition != 0 || !m.scene.cache.options.Light {
		t.Fatal("gestures did not settle")
	}
	m, _ = clickTarget(t, m, installSky)
	stale := installSceneTick(m.scene.generation)
	m, _ = update(m, tea.BlurMsg{})
	m, _ = update(m, stale)
	if m.scene.armed || m.scene.transition != 0 {
		t.Fatal("blur left a live animation")
	}
	m, _ = update(m, tea.FocusMsg{})
	m, _ = clickTarget(t, m, installCat)
	stale = installSceneTick(m.scene.generation)
	m.navigate("overview")
	m, _ = update(m, stale)
	if m.scene.armed || m.scene.cache != nil || m.scene.pet != 0 || m.page != "overview" {
		t.Fatal("a late frame escaped the onboarding page")
	}
}

func TestInstallSceneControlsRespectEditorsAndReducedView(t *testing.T) {
	m := readyInstallScene()
	m.width = 120
	m.layout()
	if strings.Contains(ansi.Strip(m.screen), "Z Pet cat") || !strings.Contains(m.contextHelp(), "M Simple") {
		t.Fatal("unavailable shortcut or missing compact view")
	}
	m, _ = update(m, key("m"))
	if !m.scene.simple || m.targetVisible(installCat) || !m.targetVisible("setup.install") || strings.Contains(m.contextHelp(), "Z Pet cat") {
		t.Fatal("simple mode did not preserve the form")
	}
	m, _ = update(m, key("M"))
	if !strings.Contains(ansi.Strip(m.screen), "First start") || m.focus != "setup.install" {
		t.Fatal("could not restore setup steps and focus")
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
	m, _ = update(m, key("Z"))
	stale := installSceneTick(m.scene.generation)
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
	m, _ = update(m, stale)
	if m.scene.cache != nil || m.scene.armed || m.scene.pet != 0 || m.targetVisible(installCat) ||
		m.targetVisible(installSky) || strings.Contains(m.screen, "▀") {
		t.Fatal("a late gesture or decoration escaped into the download summary")
	}
	if m.scene.phase != sleepcat.Download || !strings.Contains(ansi.Strip(m.screen), "Download speed") {
		t.Fatal("download is missing the speed chart")
	}
	m, _ = update(m, special(tea.KeyTab))
	assertFocus(t, m, "setup.cancel")
	m, _ = update(m, special(tea.KeyTab))
	assertFocus(t, m, "setup.details")
	m, _ = update(m, special(tea.KeyEnter))
	if !m.wizard.Details || m.targetVisible(installCat) || !strings.Contains(m.screen, "geoip.metadb") || m.focus != "content" {
		t.Fatalf("expanded grid was not reachable, focus %s:\n%s", m.focus, ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEnd))
	if !strings.Contains(m.screen, "ASN.mmdb") {
		t.Fatal("last file was not reachable")
	}
	m, _ = update(m, key("d"))
	if m.wizard.Details || m.targetVisible(installCat) || !strings.Contains(ansi.Strip(m.screen), "Download speed") || m.wizard.Cancelling {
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
	if core.ScenePhase(m.wizard) != sleepcat.Installed || strings.Contains(ansi.Strip(m.installStatus().Steps(72, true)), "✓ Add a profile") {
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
				send := func(p download.Progress) {
					m, _ = update(m, nextProgressMsg{progressMsg: progressMsg{id: m.id, progress: p, transfers: m.wizard.Transfers.Observe(p, time.Now())}})
				}
				send(download.Progress{Stage: "download", Total: 100, Downloaded: 50})
				opts := m.navigationOptions()
				initial := m.inlineInstallCard(opts, dashboardGeometry(opts).Width)
				checkScene := func(stage string) {
					t.Helper()
					opts := m.navigationOptions()
					card := m.inlineInstallCard(opts, dashboardGeometry(opts).Width)
					if card.Panel != initial.Panel || card.Clock.Y != initial.Clock.Y || m.scene.armed || m.scene.cache != nil ||
						m.targetVisible(installCat) || m.targetVisible(installSky) || strings.Contains(m.screen, "▀") {
						t.Fatalf("%s moved the panel or clock or restored a decoration at %v:\n%s", stage, size, ansi.Strip(m.screen))
					}
				}
				send(download.Progress{Stage: "verify"})
				checkScene("verify")
				report := func(status download.FileStatus) int {
					t.Helper()
					send(download.Progress{Stage: "geodata", Detail: "geoip.metadb", Total: 100, Downloaded: 50, FileStatus: status})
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
					if !m.targetVisible("setup.cancel") || !m.targetVisible("setup.details") {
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
