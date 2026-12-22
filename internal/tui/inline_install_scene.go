package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	installCat = "install-scene.cat"
	installSky = "install-scene.sky"

	// The confirmed first start shows frames 0 through 13 at 8 fps.
	awakeStretchFrames = 5
	awakeFadeFrames    = 8
)

type installScene struct {
	simple, inverted, lightTheme, blurred bool
	firstImport                           bool
	waking, welcomed                      bool
	phase                                 sleepcat.Phase
	frame, transition, pet                int
	armed                                 bool
	generation                            uint64
	cache                                 *installSceneFrame
}

type installSceneFrame struct {
	options sleepcat.Options
	lines   []string
}

type installSceneTick uint64

func (m *Model) installSceneAvailable() bool {
	o := m.layoutOptions()
	return m.sceneAvailable(o, dashboardGeometry(o))
}

func (m *Model) sceneAvailable(o dashboardOptions, g frame.Geometry) bool {
	if o.InlineInstall && m.arrival.active() {
		// Count the space that switching back from text or details recovers.
		return m.supportsInstallScene(o.Width, dashboardContentBottom(o))
	}
	return m.supportsInstallScene(g.Width, g.Height)
}

func (m *Model) supportsInstallScene(width, height int) bool {
	return !m.noColor && m.colorProfile >= colorprofile.ANSI256 && width >= 46 && height >= 15
}

// Import and the first confirmed start retain their existing illustration.
func (m *Model) landscape(width, height int, phase sleepcat.Phase, rates core.Rates, now time.Time) layout.Block {
	s := &m.scene
	if light := m.effectiveTheme() == prefs.ThemeLight; light != s.lightTheme {
		s.lightTheme, s.inverted, s.transition = light, false, 0
	}
	if phase != s.phase {
		s.frame, s.phase = 0, phase
	}
	if phase == sleepcat.Download || phase == sleepcat.Interrupted {
		// Let the trace occupy its own rows on the card, without a backdrop
		// or an animation clock. Only actual transfer samples move the tip.
		backgrounds := make([]string, height)
		for i := range backgrounds {
			backgrounds[i] = theme.Panel
		}
		frozen := phase == sleepcat.Interrupted || len(rates) == 0 || now.Sub(rates[len(rates)-1].At) >= core.StallTimeout
		chart := rates.Chart(m.locale, width, backgrounds, s.lightTheme, frozen)
		return layout.Block{Lines: strings.Split(chart, "\n")}
	}
	o := sleepcat.Options{
		Width: width, Height: height, Light: s.lightTheme != s.inverted,
		Indexed: m.colorProfile == colorprofile.ANSI256, Phase: phase,
		Frame: s.frame, Pet: s.pet, Transition: s.transition,
	}
	if phase == sleepcat.Awake {
		// Keep the stretch visible, then dissolve the landscape and finally
		// the cat. The sky can be inverted independently of the dashboard.
		o.Fade = max(0, s.frame-awakeStretchFrames) * sleepcat.FadeSteps / awakeFadeFrames
		o.ExitTo = theme.Background
		if s.lightTheme {
			o.ExitTo = theme.MistCanvas
		}
	}
	if s.cache == nil || s.cache.options != o {
		s.cache = &installSceneFrame{options: o, lines: sleepcat.Render(o)}
	}
	cat, sky := sleepcat.Regions(o)
	cat.ID, sky.ID = installCat, installSky
	return layout.Block{Lines: s.cache.lines, Targets: []layout.Region{sky, cat}}
}

func (m *Model) sceneClick(id string) bool {
	s := &m.scene
	switch id {
	case installSky:
		s.inverted = !s.inverted
		s.transition = sleepcat.Reverse(s.transition)
	case installCat:
		s.pet = 1
	default:
		return false
	}
	return true
}

func (m *Model) sceneKey(k tea.KeyPressMsg) bool {
	if !m.installSceneAvailable() {
		return false
	}
	switch {
	case shortcuts.ToggleScene.Matches(k):
		if !k.IsRepeat {
			m.scene.simple = !m.scene.simple
			m.wizard.Details = false
			if m.focus == "setup.details" {
				m.focus = "content"
			}
			m.scroll = 0
			m.revealContentFocus()
		}
		return true
	case shortcuts.TransferDetails.Matches(k):
		if m.scene.simple || m.job != "install" || m.wizard.ReadingStatus() {
			return false
		}
		if !k.IsRepeat {
			m.toggleTransferDetails()
		}
		return true
	}
	return false
}

func (m *Model) toggleTransferDetails() {
	m.wizard.Details = !m.wizard.Details
	m.scroll = 0
	// The expanded list can extend far beyond the viewport. Start at the
	// heading and keep Enter from activating a now hidden footer action.
	m.focus = "content"
}

func (m *Model) sceneHints(base string) shortcuts.Hints {
	if !m.installSceneAvailable() || m.inlineInputActive() {
		return shortcuts.Legend(base)
	}
	if m.scene.simple {
		hints := shortcuts.Legend(base)
		hints.Add(shortcuts.ToggleScene, m.tr("dashboard.setup.scene"))
		return hints
	}
	w := m.inlineInstallState()
	switch {
	case w.Step == core.Installing && w.ShowSummary() && !w.ReadingStatus() && m.focus == "content":
		base = m.tr("dashboard.setup.transferHint", w.CancelLabel(m.locale))
	case w.Step == core.Source && m.focus == "setup.install" && m.inlineCanInstall():
		base = m.tr("dashboard.setup.installHint")
		if m.arrival.active() {
			base += " · " + m.tr("navigation.hints.back")
		}
	}
	hints := shortcuts.Legend(base)
	hints.Add(shortcuts.ToggleScene, m.tr("dashboard.setup.plain"))
	return hints
}

func (m *Model) sceneVisible() bool {
	return !m.scene.blurred && !m.quitting && m.inputLayer() == layerPage && (m.scene.waking || m.targetVisible(installCat))
}

// An accepted command, a completed download or an external service change
// alone cannot wake the cat. The action and its readback must both succeed.
func (m *Model) confirmFirstStart(v resultMsg) {
	if m.scene.welcomed || !v.actionSucceeded || v.err != nil || !v.hasSnapshot || v.snapshotErr != nil ||
		!v.snapshot.HasRun || !core.Running(v.snapshot) || !m.snapshotReady || m.snapshotStale || !core.Running(m.snapshot) {
		return
	}
	m.scene.welcomed = true
	if m.notification.operation.Page != m.page || m.inputLayer() != layerPage || m.scene.simple ||
		m.page == "overview" && m.inlineInstallVisible() ||
		m.quitting || m.scene.blurred || !m.installSceneAvailable() {
		return
	}
	m.scene.waking = true
	m.scene.frame, m.scene.pet, m.scene.transition = 0, 0, 0
}

func (m *Model) firstStartBanner(width, height int, now time.Time) []string {
	// This brief response has no controls and never receives keyboard focus.
	return m.landscape(width, height, sleepcat.Awake, nil, now).Lines
}

// Only the import and first-start illustrations have a clock.
func (m *Model) syncInstallScene() tea.Cmd {
	s := &m.scene
	gesture := s.pet != 0 || s.transition != 0
	if s.cache == nil && !s.armed && !gesture {
		return nil
	}
	visible := m.sceneVisible()
	idle := s.phase == sleepcat.Idle && s.frame < 24
	if !visible || !s.waking && !gesture && !idle && !(s.phase == sleepcat.Installed && s.frame < 8) {
		if s.armed {
			s.generation++
			s.armed = false
		}
		if !visible {
			s.pet, s.transition, s.cache = 0, 0, nil
		}
		return nil
	}
	if s.armed {
		return nil
	}
	s.armed = true
	s.generation++
	id := installSceneTick(s.generation)
	return tea.Tick(time.Second/8, func(time.Time) tea.Msg { return id })
}

func (m *Model) advanceInstallScene(v installSceneTick) tea.Cmd {
	s := &m.scene
	if !s.armed || v != installSceneTick(s.generation) {
		return nil
	}
	s.armed = false
	if s.waking && m.overview.Dragging() {
		// Keep the drop targets stationary until release or cancellation.
		return nil
	}
	if !m.sceneVisible() {
		return m.syncInstallScene()
	}
	s.pet, s.transition = sleepcat.AdvanceGestures(s.pet, s.transition)
	if s.phase == sleepcat.Idle || s.phase == sleepcat.Installed {
		s.frame++
	}
	if s.waking {
		s.frame++
		if s.frame > awakeStretchFrames+awakeFadeFrames {
			s.waking = false
		}
	}
	m.renderLayout()
	return m.syncInstallScene()
}

// The install form has no animation or pointer targets outside its controls.
// During a download the only graphic is the measured speed chart.
func (m *Model) paintLandscape(d *core.InstallCard, o *dashboardOptions, width int) {
	w, r := m.inlineInstallState(), d.Chart
	m.scene.cache = nil
	m.scene.phase, m.scene.frame = core.ScenePhase(*w), 0
	if r.W == 0 {
		return
	}
	block := m.landscape(r.W, r.H, m.scene.phase, w.Transfers.Rates, o.Now)
	layout.PutRows(d.Lines, r.X, r.Y, strings.Join(block.Lines, "\n"), width)
}
