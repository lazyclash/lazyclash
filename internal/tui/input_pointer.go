package tui

import (
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/rivo/uniseg"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) inputHit(x, y int) layout.Region {
	if m.busy || m.quitting || m.notification.Covers(x, y) || m.tooltip.covers(x, y) {
		return layout.Region{}
	}
	if m.menu.IsOpen() {
		if _, r, ok := m.menu.SearchField(); ok && r.Contains(x, y) {
			return r
		}
		return layout.Region{}
	}
	if m.network.Open && m.network.Access.BindMenu.Open {
		return layout.Region{}
	}
	return m.dragHit(x, y)
}

func (m *Model) inputMouse(event tea.MouseMsg) tea.Cmd {
	press, ok := event.(tea.MouseClickMsg)
	if !ok || press.Button != tea.MouseLeft {
		return m.mouse(event)
	}
	hit := m.inputHit(press.X, press.Y)
	origin := hit.InputOrigin()
	if hit.InputWidth <= 0 || press.Y != origin.Y ||
		press.X < origin.X || press.X > origin.X+hit.InputWidth {
		return m.mouse(event)
	}
	// Re-focusing the same editor can reset its viewport, reload path
	// completions or move the popup under the pointer.
	input, id, active := m.activeInputField()
	var cmd tea.Cmd
	if active && id == hit.ID {
		m.tooltip.dismiss()
		m.hover = id
	} else {
		cmd = m.mouse(event)
		input, id, active = m.activeInputField()
	}
	if !active || id != hit.ID || input.EchoMode == textinput.EchoNone {
		return cmd
	}
	widget.ResizeInput(input, hit.InputWidth)
	column := inputScroll(*input) + press.X - origin.X
	input.SetCursor(inputPosition(input.Value(), column))
	return cmd
}

// Cursor gives the position inside the scrolled Bubbles viewport. The
// difference from the full prefix is the number of hidden display cells.
func inputScroll(input textinput.Model) int {
	input.Prompt = ""
	input.SetVirtualCursor(false)
	input.Focus()
	column, _ := searchCursorColumn(input)
	before := []rune(input.Value())[:input.Position()]
	return max(0, uniseg.StringWidth(string(before))-column)
}

func inputPosition(value string, column int) int {
	index := 0
	for g := uniseg.NewGraphemes(value); g.Next(); {
		if column < g.Width() {
			break
		}
		column -= g.Width()
		index += utf8.RuneCountInString(g.Str())
	}
	return index
}
