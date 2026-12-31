package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestSettingsHighlightsShareOnlyBlankRows(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus, m.width, m.height = "settings", "editor.configure", 160, 45
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.layout()
	first, second := findTarget(t, m, m.focus), findTarget(t, m, "network")
	if second.Y != first.Y+2 {
		t.Fatal("expected a single gap between controls")
	}
	before := m.screen
	m, _ = update(m, tea.MouseMotionMsg{X: second.X, Y: second.Y})
	cells := themeViewCells(m)
	for _, edge := range []struct {
		y                int
		glyph, ink, fill string
	}{
		{first.Y - 1, "▄", theme.SettingsRowHighlight, theme.Panel},
		{first.Y + 1, "▄", theme.SettingsRowHover, theme.SettingsRowHighlight},
		{second.Y + 1, "▀", theme.SettingsRowHover, theme.Panel},
	} {
		for x := second.X; x < second.X+second.W; x++ {
			cell := cells.CellAt(x, edge.y)
			if cell.Content != edge.glyph {
				t.Fatalf("wrong half-block at %d,%d: %q", x, edge.y, cell.Content)
			}
			expectThemeColor(t, "half-block ink", cell.Style.Fg, edge.ink)
			expectThemeColor(t, "half-block background", cell.Style.Bg, edge.fill)
		}
	}
	m, _ = update(m, tea.MouseMotionMsg{X: second.X, Y: second.Y + 1})
	if m.screen != before {
		t.Fatal("the gap captured hover or left a stale highlight")
	}
}

func TestSettingsSwitchAndSelectHoverSeparatesRowFromControl(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus = "settings", "settings.language"
	m.width, m.height, m.noColor, m.colorProfile = 160, 45, false, colorprofile.TrueColor
	m.layout()
	idle := themeViewCells(m)
	for _, id := range []string{"key-hints.toggle", "settings.logLevel", "settings.unifiedDelay", settings.AutostartID} {
		hit := findTarget(t, m, id)
		check := func(x int, overControl bool) {
			t.Helper()
			m, _ = update(m, tea.MouseMotionMsg{X: x, Y: hit.Y})
			if (m.hover == id) != overControl || m.focus != "settings.language" || findTarget(t, m, id) != hit {
				t.Fatalf("%s at x=%d: hover=%q, over control=%t, focus=%q", id, x, m.hover, overControl, m.focus)
			}
			cells := themeViewCells(m)
			for _, sample := range []int{hit.X - 1, hit.X, hit.X + hit.W} {
				expectThemeColor(t, id, cells.CellAt(sample, hit.Y).Style.Bg, theme.SettingsRowHover)
			}
			// This cell belongs to the rail or the dropdown fill in either state.
			sample := hit.X + hit.W - 3
			if changed := !cells.CellAt(sample, hit.Y).Equal(idle.CellAt(sample, hit.Y)); changed != overControl {
				t.Fatalf("%s at x=%d: control changed=%t, hover=%q", id, x, changed, m.hover)
			}
		}
		start := hit.X + widget.SelectGutter
		if hit.Switch {
			start = hit.X + hit.W - 4
		}
		for x := start; x < hit.X+hit.W; x++ {
			check(x, true)
		}
		for _, x := range []int{start - 1, hit.X, hit.X - 1, hit.X + hit.W} {
			check(x, false)
		}
		if id != settings.AutostartID && id != "settings.logLevel" {
			icon := findTarget(t, m, layout.TooltipPrefix+id)
			check(icon.X-2, false)
			check(icon.X, false)
			if m.hover != icon.ID {
				t.Fatalf("row hover displaced %s", icon.ID)
			}
			expectThemeColor(t, "help icon", themeViewCells(m).CellAt(icon.X, icon.Y).Style.Fg, theme.Accent)
		}
		for _, x := range []int{hit.X - 1, hit.X + hit.W} {
			check(start, true)
			m, _ = update(m, tea.MouseClickMsg{X: x, Y: hit.Y, Button: tea.MouseLeft})
			if m.focus != "settings.language" || m.menu.IsOpen() || m.busy {
				t.Fatalf("click outside %s at x=%d activated a control or moved focus", id, x)
			}
		}
	}
}

func TestSettingsWrappedRowHoverFollowsViewport(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.page, m.focus = "settings", "settings.startPage"
	m.width, m.height, m.noColor, m.colorProfile = 26, 24, false, colorprofile.TrueColor
	m.layout()
	g := m.viewport()
	field := findTarget(t, m, "settings.language")
	labelX, labelY := g.X+2, field.Y-1
	if !strings.Contains(strings.Split(m.screen, "\n")[labelY], m.tr("dashboard.language.title")) {
		t.Fatal("expected the language label to wrap above its dropdown")
	}
	m, _ = update(m, tea.MouseMotionMsg{X: labelX, Y: labelY})
	cells := themeViewCells(m)
	for _, y := range []int{labelY, field.Y} {
		for _, x := range []int{g.X, g.X + g.Width - 1} {
			expectThemeColor(t, "wrapped row", cells.CellAt(x, y).Style.Bg, theme.SettingsRowHover)
		}
	}
	expectThemeColor(t, "idle field", cells.CellAt(field.X+int(field.HoverInset), field.Y).Style.Bg, theme.Raised)
	m, _ = update(m, tea.MouseClickMsg{X: labelX, Y: labelY, Button: tea.MouseLeft})
	if m.menu.IsOpen() || m.focus != "settings.startPage" {
		t.Fatal("clicking the wrapped label activated the dropdown or moved focus")
	}

	// Leave the control visible but scroll its label behind the page header.
	m.hover, m.scroll = "", field.Y-g.Y
	m.renderLayout()
	m, _ = update(m, tea.MouseMotionMsg{X: g.X, Y: g.Y})
	expectThemeColor(t, "visible part", themeViewCells(m).CellAt(g.X, g.Y).Style.Bg, theme.SettingsRowHover)
	m, _ = update(m, tea.MouseMotionMsg{X: labelX, Y: g.Y - 1})
	expectThemeColor(t, "header", themeViewCells(m).CellAt(g.X, g.Y).Style.Bg, theme.Panel)
}

func TestSettingsPointerFocus(t *testing.T) {
	newSettings := func(t *testing.T) Model {
		t.Helper()
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		directionCleanup(t, &m)
		m.page, m.focus = "settings", "nav.settings"
		m.width, m.height = 160, 45
		m.noColor, m.colorProfile = false, colorprofile.TrueColor
		m.layout()
		return m
	}
	checkRow := func(t *testing.T, m Model, id string, highlighted bool) {
		t.Helper()
		assertFocus(t, m, id)
		hit := findTarget(t, m, id)
		row := uv.NewScreenBuffer(m.width, 1)
		uv.NewStyledString(strings.Split(m.screen, "\n")[hit.Y]).Draw(row, row.Bounds())
		// Include the gap before switches and dropdowns to sample their row background.
		found := false
		for x := max(0, hit.X-1); x < hit.X+hit.W; x++ {
			style := row.CellAt(x, 0).Style
			want := style
			want.Bg = lipgloss.Color(theme.SettingsRowHighlight)
			found = found || style.Equal(&want)
		}
		if found != highlighted {
			t.Errorf("%s has focus background = %t, want %t", id, found, highlighted)
		}
	}

	t.Run("switch and Tab", func(t *testing.T) {
		m := newSettings(t)
		const id = "key-hints.toggle"
		m, save := clickTarget(t, m, id)
		m = finishKeyHintsSave(t, m, save)
		if !m.keyHints.hidden {
			t.Fatal("switch did not hide the footer")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, key("?"))
		if m.tooltip.bounds.W == 0 {
			t.Fatal("mouse-focused switch lost its keyboard tooltip")
		}
		m, _ = update(m, special(tea.KeyEscape))
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, settings.ScrollbarsID, true)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "editor.configure", true)
	})
	t.Run("dropdown", func(t *testing.T) {
		m := newSettings(t)
		const id = "settings.theme"
		m, _ = clickTarget(t, m, id)
		if !m.menu.IsOpen() {
			t.Fatal("theme menu did not open")
		}
		m, _ = update(m, special(tea.KeyUp), special(tea.KeyEscape))
		if m.menu.IsOpen() {
			t.Fatal("Esc did not close the menu")
		}
		checkRow(t, m, id, false)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "settings.iconStyle", true)
		m, _ = update(m, special(tea.KeyTab))
		checkRow(t, m, "key-hints.toggle", true)
	})
	t.Run("proxy ports", func(t *testing.T) {
		m := newSettings(t)
		const id = "runtime-settings"
		m, cmd := clickTarget(t, m, id)
		m, _ = update(m, actionCmd(t, cmd)())
		if !m.network.Open || m.network.Step != "edit" {
			t.Fatal("port editor did not open")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.network.Open {
			t.Fatal("Esc did not close the port editor")
		}
		checkRow(t, m, id, false)
	})
}
