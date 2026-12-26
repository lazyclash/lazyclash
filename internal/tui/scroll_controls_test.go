package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestContentScrollbarClicksMoveByPageAndRailPosition(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.width = 200
	m.layout()
	g := dashboardGeometry(m.dashboardOptions())
	maximum := max(0, m.total-g.Height)
	if maximum <= 0 {
		t.Fatal("fixture does not overflow the content viewport")
	}
	railX := min(m.width-1, g.X+g.Width)
	cell := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[g.Y], railX, railX+1))
	if cell != "│" && cell != "┃" {
		t.Fatalf("content scrollbar rail is not visible by default: %q", cell)
	}

	click := func(x, y int) {
		t.Helper()
		m, _ = update(m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	}
	click(railX, g.Y+g.Height-1)
	if want := min(maximum, max(1, g.Height-1)); m.scroll != want {
		t.Fatalf("down marker moved to %d, want %d", m.scroll, want)
	}
	click(railX, g.Y)
	if m.scroll != 0 {
		t.Fatalf("up marker did not return to the top, got %d", m.scroll)
	}
	click(railX, g.Y+g.Height/2)
	if m.scroll <= 0 || m.scroll >= maximum {
		t.Fatalf("rail click did not select an interior position: %d/%d", m.scroll, maximum)
	}
	m.scroll = 0
	m.layout()
	markerX := min(m.width-1, g.X+g.Width)
	click(markerX, g.Y+g.Height-1)
	if m.scroll == 0 {
		t.Fatal("visible direction marker did not respond to a click")
	}
	m.scroll = maximum
	m.layout()
	click(markerX, g.Y+g.Height-1)
	if m.scroll >= maximum {
		t.Fatal("bottom up marker did not move the content upward")
	}
}

func TestSidebarScrollbarButtonsMoveCompactDrawer(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.width, m.height = 80, 9
	m.sidebarOpen = true
	m.layout()
	g := sidebarGeometry(m.dashboardOptions(), true)
	railCell := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[g.menuY], g.width-1, g.width))
	if railCell != "│" && railCell != "┃" {
		t.Fatalf("sidebar scrollbar rail is not visible by default: %q", railCell)
	}
	down := findTarget(t, m, sidebarScrollDownID)
	if down.W == 0 {
		t.Fatal("compact drawer did not expose a down button")
	}
	before := m.sidebar.viewport.YOffset()
	m, _ = update(m, tea.MouseClickMsg{X: down.X, Y: down.Y, Button: tea.MouseLeft})
	if m.sidebar.viewport.YOffset() <= before {
		t.Fatalf("down button did not move the drawer: %d -> %d", before, m.sidebar.viewport.YOffset())
	}
	up := findTarget(t, m, sidebarScrollUpID)
	m, _ = update(m, tea.MouseClickMsg{X: up.X, Y: up.Y, Button: tea.MouseLeft})
	if m.sidebar.viewport.YOffset() != before {
		t.Fatalf("up button did not move the drawer back: got %d, want %d", m.sidebar.viewport.YOffset(), before)
	}
	rail := findTarget(t, m, sidebarScrollRailID)
	m, _ = update(m, tea.MouseClickMsg{X: rail.X, Y: rail.Y + rail.H - 1, Button: tea.MouseLeft})
	if !m.sidebar.viewport.AtBottom() {
		t.Fatal("drawer rail did not jump to its last item")
	}
}

func TestScrollbarsPreferenceControlsContentWithoutDisablingScroll(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	m := ready(b)
	m.page, m.width, m.height = "settings", 80, 24
	focusControl(&m, settings.ScrollbarsID)
	rail := findTarget(t, m, contentScrollRailID)
	m, cmd := update(m, special(tea.KeySpace))
	if !m.busy || m.hideScrollbars {
		t.Fatal("visibility changed before saving")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.hideScrollbars || !b.prefs.HideScrollbars || m.focus != settings.ScrollbarsID {
		t.Fatal("saving did not hide the scrollbar and keep focus")
	}
	for _, target := range m.targets {
		if isScrollControlID(target.ID) {
			t.Fatalf("invisible scrollbar still handles clicks: %s", target.ID)
		}
	}
	m, _ = click(m, rail)
	if m.scroll != 0 {
		t.Fatal("clicking a hidden scrollbar moved the page")
	}
	m, _ = update(m, tea.MouseWheelMsg{X: rail.X, Y: rail.Y, Button: tea.MouseWheelDown})
	if m.scroll == 0 {
		t.Fatal("wheel scrolling stopped when the scrollbar was hidden")
	}
	m, _ = update(m, special(tea.KeyPgUp))
	if m.scroll != 0 {
		t.Fatal("Page Up did not return to the top")
	}

	m = ready(b)
	m.page, m.width, m.height = "settings", 80, 24
	m.layout()
	if !m.hideScrollbars || hasAction(m.targets, contentScrollRailID) {
		t.Fatal("reopening ignored the saved preference")
	}
	m, cmd = clickTarget(t, m, settings.ScrollbarsID)
	m, _ = update(m, actionCmd(t, cmd)())
	if b.prefs.HideScrollbars || !hasAction(m.targets, contentScrollRailID) {
		t.Fatal("clicking the switch did not restore the scrollbar")
	}
}

func TestScrollbarsFailedSaveKeepsVisibility(t *testing.T) {
	m := settingsNavigation(t, 80, 24, settings.ScrollbarsID)
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, scrollbarsSavedMsg{id: m.id, hidden: true, err: errors.New("disk full")})
	if m.busy || m.hideScrollbars || !hasAction(m.targets, contentScrollRailID) || !strings.Contains(m.failure, "disk full") {
		t.Fatalf("failed save left busy=%v hidden=%v error=%q", m.busy, m.hideScrollbars, m.failure)
	}
}

func TestHiddenSidebarScrollbarKeepsDrawerScrollable(t *testing.T) {
	m := proxyHoverModel(t, 48)
	m.width, m.height, m.sidebarOpen = 80, 9, true
	before := sidebarGeometry(m.dashboardOptions(), true)
	m.hideScrollbars = true
	m.layout()
	g := sidebarGeometry(m.dashboardOptions(), true)
	if g.height != before.height+1 {
		t.Fatal("hidden scrollbar still reserves the bottom arrow row")
	}
	if hasAction(m.targets, sidebarScrollRailID) || hasAction(m.targets, sidebarScrollDownID) ||
		strings.Contains(ansi.Strip(m.screen), "┃") {
		t.Fatal("compact drawer still shows a scrollbar or offers a scrollbar action")
	}
	m, _ = update(m, tea.MouseWheelMsg{X: 2, Y: g.menuY, Button: tea.MouseWheelDown})
	if m.sidebar.viewport.AtTop() || hasAction(m.targets, sidebarScrollUpID) {
		t.Fatal("drawer should scroll without exposing the up arrow")
	}
}
