package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

func TestGraphicalHoverMotion(t *testing.T) {
	t.Setenv("LAZYCLASH_ICONS", "auto")
	m := graphicalDashboard(t)
	m.width, m.height = 160, 49
	m.layout()
	const id = "nav.profiles"
	idle := targetIcon(t, m, id)
	point := tea.MouseMotionMsg{X: idle.X, Y: idle.Y}
	m, cmd := update(m, point)
	first := targetIcon(t, m, id)
	start := m.controlMotion
	if cmd == nil || start.due.IsZero() || !start.pointer || first.Image == idle.Image {
		t.Fatal("hover did not immediately tint the icon")
	}
	m, _ = update(m, point)
	if m.controlMotion.due != start.due {
		t.Fatal("stationary hover restarted the timer")
	}
	canvas := m.canvas
	hit := findTarget(t, m, id)
	m, cmd = update(m, controlTick{due: start.due, at: start.start.Add(50 * time.Millisecond)})
	mid := targetIcon(t, m, id)
	if cmd == nil || canvas != m.canvas || mid.Image == first.Image || hit != findTarget(t, m, id) {
		t.Fatal("intermediate tint should update only the artwork")
	}
	active := m.controlMotion
	m, cmd = update(m, controlTick{due: start.due, at: start.start.Add(time.Second)})
	if cmd != nil || m.controlMotion.due != active.due {
		t.Fatal("a stale tick ended the current transition")
	}
	m, cmd = update(m, controlTick{due: active.due, at: start.start.Add(time.Second)})
	end := targetIcon(t, m, id)
	if cmd != nil || !m.controlMotion.due.IsZero() || end.Image == mid.Image || end.Image == idle.Image {
		t.Fatal("motion did not settle on the final icon")
	}
	m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
	if m.controlMotion.due.IsZero() {
		t.Fatal("hover exit did not begin")
	}
	previous := m.controlMotion
	m, _ = update(m, tea.BlurMsg{})
	if !m.controlMotion.due.IsZero() {
		t.Fatal("blur kept an animation alive")
	}
	m, cmd = update(m, controlTick{due: previous.due, at: previous.due})
	if cmd != nil || !m.controlMotion.due.IsZero() {
		t.Fatal("stale tick restarted a blurred window")
	}
}

func TestGraphicalMotionEndsWhenDrawerCloses(t *testing.T) {
	t.Setenv("LAZYCLASH_ICONS", "auto")
	m := graphicalDashboard(t)
	m.width, m.height, m.sidebarOpen = 80, 24, true
	m.layout()
	icon := targetIcon(t, m, "nav.profiles")
	m, _ = update(m, tea.MouseMotionMsg{X: icon.X, Y: icon.Y})
	s := m.controlMotion
	if s.due.IsZero() || m.inputLayer() != layerDrawer {
		t.Fatal("drawer hover did not start")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.inputLayer() != layerPage || !m.controlMotion.due.IsZero() {
		t.Fatal("a closed drawer retained its hover animation on the page")
	}
	m, cmd := update(m, controlTick{due: s.due, at: s.due})
	if cmd != nil || !m.controlMotion.due.IsZero() {
		t.Fatal("a stale drawer frame rescheduled itself")
	}
}

func TestGraphicalMotionFallbacks(t *testing.T) {
	t.Setenv("LAZYCLASH_ICONS", "auto")
	for _, tc := range []struct {
		option   string
		protocol tea.ImageProtocol
		profile  colorprofile.Profile
	}{
		{"SSH_TTY=/dev/pts/1", tea.ImageProtocolKitty, colorprofile.TrueColor},
		{"LAZYCLASH_REDUCE_MOTION=1", tea.ImageProtocolKitty, colorprofile.TrueColor},
		{"TERM_PROGRAM=kitty", tea.ImageProtocolKitty, colorprofile.ANSI256},
		{"TERM_PROGRAM=iTerm2", tea.ImageProtocolITerm2, colorprofile.TrueColor},
	} {
		m := graphicalDashboard(t)
		m.width, m.height = 160, 49
		m, _ = update(m, tea.EnvMsg{"TERM=xterm-kitty", tc.option}, tea.ImageSupportMsg{Protocol: tc.protocol, CellWidth: 10, CellHeight: 20}, tea.ColorProfileMsg{Profile: tc.profile})
		hit := findTarget(t, m, "nav.profiles")
		m, _ = update(m, tea.MouseMotionMsg{X: hit.X + 3, Y: hit.Y + 1})
		if m.hover != "nav.profiles" || !m.controlMotion.due.IsZero() {
			t.Errorf("%s/%v: hover did not settle immediately", tc.option, tc.profile)
		}
		if m.capabilities.ReducedMotion() {
			m.animateSwitch("toggle", true)
			if len(m.switchMotion.slides) > 0 {
				t.Fatal("switch ignored reduced motion")
			}
		}
	}
}
