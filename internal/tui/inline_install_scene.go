package tui

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/internal/sleepcat"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	installCat = "install-scene.cat"
	installSky = "install-scene.sky"

	// The confirmed first start shows frames 0 through 13 at 8 fps.
	awakeStretchFrames = 5
	awakeFadeFrames    = 8
)

// Limit the reading width even when a panel spans the entire viewport.
func installPanelInset(width int) int {
	const maxContent = 120
	return max(2, (width-maxContent+1)/2)
}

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
	options  sleepcat.Options
	last     installRate
	frozen   bool
	language string
	lines    []string
	water    []string // Reflection from the panel's landing row to the bottom of the terminal.
}

type installSceneTick uint64

func (m *Model) installSceneAvailable() bool {
	o := m.dashboardOptions()
	if o.InlineInstall && m.arrival.active() {
		// Count the space that switching back from text or details recovers.
		return m.supportsInstallScene(o.Width, dashboardContentBottom(o))
	}
	g := dashboardGeometry(o)
	return m.supportsInstallScene(g.width, g.height)
}

func (m *Model) supportsInstallScene(width, height int) bool {
	return !m.noColor && m.colorProfile >= colorprofile.ANSI256 && width >= 46 && height >= 15
}

func (w wizardState) showInstallSummary() bool {
	// Keep all diagnostics and the individual outcomes immediately visible
	// if optional files need attention.
	if geo := w.result.GeoData; w.step == stepResult && geo != nil &&
		(geo.Cancelled || geo.Warning != "" || len(geo.Failed) > 0 || len(geo.Skipped) > 0) {
		return false
	}
	return !(w.step == stepInstalling && w.details) && w.step != stepConfirm
}

func (m *Model) illustratedInstall(w wizardState) bool {
	return !m.scene.simple && m.installSceneAvailable() && w.showInstallSummary() &&
		!(w.step == stepVersion && m.installPlatformUnavailable())
}

func installCatPhase(w wizardState) sleepcat.Phase {
	switch {
	case w.step == stepResult && w.err == "":
		return sleepcat.Installed
	case w.step == stepResult && w.failedStage == "download" && w.plan.Local == "" && !w.localMode:
		return sleepcat.Interrupted
	case w.step != stepInstalling:
		return sleepcat.Idle
	case w.transfers.geoStarted:
		return sleepcat.Geo
	case w.downloadingCore():
		return sleepcat.Download
	default:
		return sleepcat.Verify
	}
}

// Painting is separate from calculating the logical controls. A keyboard
// traversal never rasterizes the sky or acquires decorative focus stops.
func (m *Model) landscape(width, height, lakeRows int, phase sleepcat.Phase, rates installRates, now time.Time) layout.Block {
	s := &m.scene
	if light := m.effectiveTheme() == preferences.ThemeLight; light != s.lightTheme {
		s.lightTheme, s.inverted, s.transition = light, false, 0
	}
	if phase != s.phase {
		// GeoData changes the tracks below the cat, not its breathing or
		// the phase of the rising Zs.
		if s.phase != sleepcat.Verify || phase != sleepcat.Geo {
			s.frame = 0
		}
		s.phase = phase
	}
	o := sleepcat.Options{
		Width: width, Height: height - lakeRows, Roomy: lakeRows > 0, Light: s.lightTheme != s.inverted,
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
	var latest installRate
	if len(rates) > 0 {
		latest = rates[len(rates)-1]
	}
	lang := m.locale.Language()
	frozen := phase == sleepcat.Interrupted || phase == sleepcat.Download && now.Sub(latest.at) >= stalledTransfer
	depth := 0
	if m.arrival.phase == arrivalOpening || lakeRows > 0 {
		depth = m.height - o.Height
	}
	if s.cache == nil || s.cache.options != o || s.cache.last != latest || s.cache.language != lang || s.cache.frozen != frozen ||
		len(s.cache.water) != depth-lakeRows {
		rows := sleepcat.Render(o)
		if r, bg := sleepcat.Chart(o); r.W > 0 {
			chart := m.installChart(rates, r.W, bg, o.Daytime(), frozen)
			layout.PutRows(rows, r.X, r.Y, chart, o.Width)
		}
		// Sample the same reflection before and after the rise. Drawing just
		// the uncovered strip at a new depth would move every reflected pixel.
		water := sleepcat.Lake(o, depth)
		rows = append(rows, water[:lakeRows]...)
		s.cache = &installSceneFrame{options: o, last: latest, language: lang, lines: rows, water: water[lakeRows:], frozen: frozen}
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
			m.wizard.details = false
			if m.focus == "setup.details" {
				m.focus = "content"
			}
			m.scroll = 0
			m.revealContentFocus()
		}
		return true
	case shortcuts.ToggleSky.Matches(k):
		return m.targetVisible(installSky) && (k.IsRepeat || m.sceneClick(installSky))
	case shortcuts.PetCat.Matches(k):
		return m.targetVisible(installCat) && (k.IsRepeat || m.sceneClick(installCat))
	case shortcuts.TransferDetails.Matches(k):
		if m.scene.simple || m.job != "install" || m.wizard.readingInstallStatus() {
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
	m.wizard.details = !m.wizard.details
	m.scroll = 0
	// The expanded list can extend far beyond the viewport. Start at the
	// heading and keep Enter from activating a now hidden footer action.
	m.focus = "content"
}

func (m *Model) transferDisclosure(w wizardState) string {
	label := "dashboard.setup.details"
	if w.details {
		label = "dashboard.setup.summary"
	}
	return shortcuts.TransferDetails.Help().Key + "  " + m.tr(label)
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
	if m.scene.cache == nil {
		return shortcuts.Legend(base)
	}
	switch {
	case w.step == stepInstalling && !w.readingInstallStatus() && m.focus == "content":
		base = m.tr("dashboard.setup.transferHint", m.installCancelLabel(w))
	case w.step == stepVersion && m.focus == "setup.install" && m.inlineCanInstall():
		base = m.tr("dashboard.setup.installHint")
		if m.arrival.active() {
			base += " · " + m.tr("navigation.hints.back")
		}
	}
	key := "dashboard.setup.day"
	if (m.effectiveTheme() == preferences.ThemeLight) != m.scene.inverted {
		key = "dashboard.setup.night"
	}
	// Let the footer drop the playful shortcut first on narrow screens.
	hints := shortcuts.Legend(base)
	hints.Add(shortcuts.ToggleSky, m.tr(key))
	hints.Add(shortcuts.ToggleScene, m.tr("dashboard.setup.plain"))
	hints.Add(shortcuts.PetCat, m.tr("dashboard.setup.pet"))
	return hints
}

func (m *Model) sceneVisible() bool {
	return !m.scene.blurred && !m.quitting && m.inputLayer() == layerPage && (m.scene.waking || m.targetVisible(installCat))
}

// An accepted command, a completed download or an external service change
// alone cannot wake the cat. The action and its readback must both succeed.
func (m *Model) confirmFirstStart(v resultMsg) {
	if m.scene.welcomed || !v.actionSucceeded || v.err != nil || !v.hasSnapshot || v.snapshotErr != nil ||
		!v.snapshot.HasRun || !installedCoreRunning(v.snapshot) || !m.snapshotReady || m.snapshotStale || !installedCoreRunning(m.snapshot) {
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
	return m.landscape(width, height, 0, sleepcat.Awake, nil, now).Lines
}

// The existing job spinner supplies motion during the transfer. Idle artwork
// settles after one breath. Only finite gestures need their own clock.
func (m *Model) syncInstallScene() tea.Cmd {
	s := &m.scene
	gesture := s.pet != 0 || s.transition != 0
	if s.cache == nil && !s.armed && !gesture {
		return nil
	}
	visible := m.sceneVisible()
	if !visible || !s.waking && !gesture &&
		!(s.phase == sleepcat.Idle && s.frame < 24 || s.phase == sleepcat.Installed && s.frame < 8) {
		if s.armed {
			s.generation++
			s.armed = false
		}
		// An overlay owns the input targets while the scene is still painted.
		paused := s.cache != nil && !s.blurred && !m.quitting && m.inputLayer() != layerPage &&
			m.page == "overview" && m.inlineInstallVisible()
		if !visible && !paused {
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
	interval := time.Second / 8
	if m.arrival.phase == arrivalCard && s.cache.options.Roomy && s.phase == sleepcat.Idle && s.pet == 0 && s.transition == 0 {
		interval = time.Second / 5
	}
	return tea.Tick(interval, func(time.Time) tea.Msg { return id })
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

func (m *Model) advanceTransferScene() {
	if m.job == "install" && m.sceneVisible() {
		m.scene.frame++
	}
}

func (d *inlineInstallDocument) reserveLandscape(width, height int) {
	free := height - d.panel.H
	if free < 5 {
		return
	}
	d.panel.Y = free
	if d.floating() {
		// Reserve at least one row on either side of the card. Give extra
		// rows to the lake only if the artwork keeps its integer scale.
		water := 2
		if d.roomy {
			water += min(3, sleepcat.SpareRows(width, free-2))
		}
		d.lakeRows = water / 2
		d.panel.Y -= water - d.lakeRows
	} else if d.roomy && free >= 20 {
		d.lakeRows = 2
	}
	rows := make([]string, height)
	copy(rows[d.panel.Y:], d.Lines)
	d.Lines = rows
	d.offsetControls(0, d.panel.Y)
}

func (d *inlineInstallDocument) paintLandscape(o *dashboardOptions, width int) {
	p := d.panel
	if p.Y == 0 {
		d.model.scene.cache = nil
		return
	}
	w := d.model.inlineInstallState()
	// A floating card fits without scrolling. Extend the sky through the
	// row reserved for the elapsed time on long results and diagnostics.
	top := 0
	if d.floating() {
		top = o.BodyTopRows
	}
	block := d.model.landscape(width, top+p.Y, d.lakeRows, installCatPhase(w), w.transfers.rates, o.Now)
	if top > 0 {
		o.BodyTop.Lines = block.Lines[:top]
		for i := range block.Targets {
			block.Targets[i].Y -= top
		}
	}
	copy(d.Lines, block.Lines[top:])
	d.Targets = append(d.Targets, block.Targets...)
	a := &d.model.arrival
	if d.floating() || a.phase == arrivalOpening {
		panel := strings.Join(d.Lines[p.Y:p.Y+p.H], "\n")
		if a.phase == arrivalOpening {
			a.panelX, a.panel = p.X, panel
		}
		if d.floating() {
			copy(d.Lines[p.Y:], d.model.scene.cache.water)
			layout.PutRows(d.Lines, p.X, p.Y, panel, width)
		}
	}
}
