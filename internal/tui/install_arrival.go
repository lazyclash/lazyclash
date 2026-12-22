package tui

import (
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const arrivalReveal = 210 * time.Millisecond

type arrivalPhase uint8

const (
	arrivalOff arrivalPhase = iota
	arrivalPending
	arrivalCard
	arrivalNavigation
)

// The installation card is interactive as soon as the snapshot identifies
// a fresh instance. Only the handoff to navigation has a timeline.
type installArrival struct {
	phase   arrivalPhase
	start   time.Time
	elapsed time.Duration
}

type arrivalTick struct{ start, now time.Time }

func (a installArrival) moving() bool {
	return a.phase == arrivalNavigation
}

func (a installArrival) active() bool {
	return a.phase == arrivalCard
}

func (m *Model) canFillInstallScreen() bool {
	return !m.scene.simple && m.supportsInstallScene(m.width, frame.ContentBottom(m.height, m.keyHints.hidden))
}

func (m *Model) installFillsScreen() bool {
	return m.arrival.active() && m.page == "overview" && m.inlineInstallVisible() && m.canFillInstallScreen()
}

func (m *Model) configureInstallScreen(o *dashboardOptions) {
	if !m.installFillsScreen() {
		return
	}
	o.installOnly = true
	// Only transfer and result headings have a clock to pin. The source
	// form can use the full height, including on a lookup error.
	w := m.inlineInstallState()
	if (w.Step == core.Installing || w.Step == core.Result) && (w.Details || w.Problem != "" || !w.ShowSummary()) {
		o.BodyTopRows = 1
	}
}

// Decide once, after the inline version lookup has started, before layout.
// In particular, Installed can become true well before GeoData finishes.
func (m *Model) prepareArrival() {
	a := &m.arrival
	switch a.phase {
	case arrivalPending:
		init := m.logoIntro
		if !init.loaded {
			return
		}
		if !init.sized || !init.colored {
			// A ready form or an error must remain reachable even if the
			// terminal never reports its capabilities.
			if m.inlineVersionCtx == nil {
				a.phase = arrivalOff
			}
			return
		}
		a.phase = arrivalOff
		s := &m.snapshot
		if init.used || !m.snapshotReady || m.snapshotStale || s.Installed || s.HasRun ||
			profileview.HasSaved(s.Profiles) || m.page != "overview" || !m.wizard.Inline ||
			m.wizard.Step != core.Source || m.wizard.LocalMode || m.installPlatformUnavailable() ||
			m.focus != "setup.install" || m.scene.blurred || m.quitting || m.inputLayer() != layerPage ||
			!m.canFillInstallScreen() {
			return
		}
		a.phase = arrivalCard
	case arrivalCard:
		if m.page == "profiles" && m.scene.firstImport || m.startingInstalledCore() {
			*a = installArrival{}
			if m.canFillInstallScreen() {
				a.phase = arrivalNavigation
			}
		} else if m.page != "overview" || !m.inlineInstallVisible() || m.sidebarOpen ||
			m.focus == "menu" || strings.HasPrefix(m.focus, "nav.") {
			*a = installArrival{}
		}
	}
}

func (m *Model) syncArrival() tea.Cmd {
	a := &m.arrival
	if !a.moving() {
		return nil
	}
	if m.inputLayer() != layerPage || m.quitting || m.scene.blurred || m.scene.waking || m.failure != "" {
		*a = installArrival{}
		return nil
	}
	if !a.start.IsZero() {
		return nil
	}
	a.start = time.Now()
	return a.next()
}

// Only navigation moves. Never dispatch a click to a moving target. A key
// or paste goes straight to the destination, including the import editor.
func (m *Model) arrivalInput(msg tea.Msg) bool {
	a := &m.arrival
	if a.phase == arrivalOff || a.phase == arrivalCard {
		return false
	}
	switch v := msg.(type) {
	case tea.KeyPressMsg, tea.BlurMsg, tea.PasteMsg:
		*a = installArrival{}
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		moving := a.moving()
		*a = installArrival{}
		return moving
	case tea.MouseMsg:
		return a.moving()
	case tea.WindowSizeMsg:
		if a.moving() && (v.Width != m.width || v.Height != m.height) {
			*a = installArrival{}
		}
	case tea.ColorProfileMsg:
		if a.moving() && v.Profile != m.colorProfile {
			*a = installArrival{}
		}
	}
	return false
}

func (a installArrival) next() tea.Cmd {
	wait := min(time.Second/30, arrivalReveal-a.elapsed)
	return tea.Tick(wait, func(now time.Time) tea.Msg { return arrivalTick{a.start, now} })
}

func (m *Model) advanceArrival(t arrivalTick) tea.Cmd {
	a := &m.arrival
	if !a.moving() || t.start != a.start {
		return nil
	}
	a.elapsed = t.now.Sub(a.start)
	if a.elapsed >= arrivalReveal {
		*a = installArrival{}
		return nil
	}
	return a.next()
}

// Quantize eased wall time, so a slow terminal drops frames instead of
// extending the handoff. Both endpoints are exact.
func arrivalCells(elapsed, duration time.Duration, cells int) int {
	t := min(1.0, max(0.0, float64(elapsed)/float64(duration)))
	return int(math.Round(float64(cells) * t * t * (3 - 2*t)))
}

func (m *Model) arrivalScreen() string {
	a := m.arrival
	switch a.phase {
	case arrivalPending:
		if m.id != 1 || m.page != "overview" || m.snapshotReady {
			return m.screen
		}
		// Do not suggest an installation until the snapshot confirms one
		// is needed. A pending version check never covers the controls.
		loading := layout.Center(layout.Block{Lines: []string{m.tr("empty.loading")}}, m.width, m.height)
		return theme.Render(strings.Join(loading.Lines, "\n"), theme.Muted, theme.SidebarBackground, false)
	case arrivalNavigation:
		o := m.dashboardOptions()
		g := dashboardGeometry(o)
		rows := strings.Split(m.screen, "\n")
		rail := 0
		if g.Sidebar {
			rail = frame.SidebarWidth
		}
		x := rail - arrivalCells(a.elapsed, arrivalReveal, rail)
		y := g.ContentY - arrivalCells(a.elapsed, arrivalReveal, g.ContentY)
		// Center the destination body at its final width while its header
		// and sidebar slide into place. Never reflow text between ticks.
		left, right := strings.Repeat(" ", x/2), strings.Repeat(" ", x-x/2)
		for i := range dashboardContentBottom(o) {
			body := rows[i]
			if i < g.ContentY {
				body = ""
				if i+y < g.ContentY {
					body = rows[i+y]
				}
			}
			strip := layout.Slice(rows[i], x, rail)
			if strip != "" {
				// A wide glyph clipped at the left edge leaves one padded cell.
				strip = theme.Render(strip, theme.Muted, theme.SidebarBackground, false)
			}
			rows[i] = strip + left + layout.Slice(body, rail, o.Width) + right
		}
		return strings.Join(rows, "\n")
	}
	return m.screen
}
