package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) renderQuickActions(base string, o dashboardOptions) (string, []layout.Region) {
	const inset = widget.DialogPadding
	width := min(widget.MaxInputWidth+2*inset, max(1, m.width-2))
	inner := width - 2*inset
	height := m.modalHeight()
	if inner < 8 || height < 5 {
		s := m.newModalSurface(width, min(height, 3))
		s.Put(1, s.Bounds.H/2, layout.Crop(m.resizeDialogMessage(), width-2))
		return s.Render(base), nil
	}

	// Keep the search field stationary while filtering. Short windows give
	// its border and the gap below it to the list before dropping any rows.
	q := &m.quick
	title, empty := m.tr("quick.title"), m.tr("quick.empty")
	capacity := quickActionRows
	if p := q.picker; p != nil {
		title, capacity = p.title, min(capacity, len(p.control.Items))
		if p.control.NoMatches != "" {
			empty = p.control.NoMatches
		}
		if !m.quickPickerCurrent(p) {
			q.items, empty = nil, m.tr("quick.changed")
		} else if q.items == nil {
			q.items = p.matches(m.input.Value())
		}
	} else {
		q.refresh(m.quickActionMatches(o))
		if len(q.items) == 0 && strings.TrimSpace(m.input.Value()) == "" {
			empty = m.tr("quick.unavailable")
		}
	}
	q.move(0)
	field := m.textFormField(formInputID, &m.input, inner, height < 13, false)
	top := 2 + len(field.Lines)
	if height >= 13 {
		top++
	}
	rows := min(capacity, height-top-1)
	s := m.newModalSurface(width, top+rows+1)
	s.PutBlock(inset, 1, modal.Title(title, inner))
	count := fmt.Sprintf("%d / %d", q.selected+1, len(q.items))
	if len(q.items) > 0 && ansi.StringWidth(title+count)+2 <= inner {
		s.Put(width-inset-ansi.StringWidth(count), 1, theme.Render(count, theme.Muted, modalBackground, false))
	}
	hits := s.PutBlock(inset, 2, field)
	if len(q.items) == 0 {
		s.Put(inset, top, theme.Render(layout.Crop(empty, inner), theme.Muted, modalBackground, false))
	}
	start := max(0, q.selected-rows+1)
	for i := start; i < min(start+rows, len(q.items)); i++ {
		a, y := q.items[i], top+i-start
		s.Put(inset, y, m.quickActionRow(a, inner, i == q.selected))
		hits = append(hits, s.Screen(layout.Region{ID: a.id, X: inset, Y: y, W: inner, H: 1}))
	}
	return s.Render(base), hits
}

func (m *Model) quickActionRow(a quickAction, width int, selected bool) string {
	if p := m.quick.picker; p != nil {
		option := widget.MenuItem{Label: a.label, Suffix: a.detail, Checked: a.value == p.control.Value}
		return m.icons().SelectOptionRow(option, width, selected, a.id == m.hover, 0)
	}
	bg, marker := modalBackground, "  "
	if selected {
		bg, marker = theme.ModalRowSelected, widget.IconFocus+" "
	} else if a.id == m.hover {
		bg = theme.ModalRowHover
	}
	label := a.label
	if a.detail != "" && ansi.StringWidth(label+" · "+a.detail) > width-2 {
		switch a.id {
		case "terminal.toggle":
			label, a.detail = m.tr("quick.disableHere"), ""
			if a.on {
				label = m.tr("quick.enableHere")
			}
		case networkview.TerminalDetails:
			label = m.tr("terminal.title")
		}
	}
	if a.detail != "" {
		label += theme.Render(" · "+a.detail, theme.Muted, bg, false)
	}
	kind, ink := m.tr(a.kind()), theme.Muted
	if a.kind() == "quick.run" {
		ink = theme.Accent
	}
	// Verbs and the Enter hint still distinguish navigation from a write
	// when the right column would cut into the command or its scope.
	if width >= 44 && ansi.StringWidth(a.label+kind)+6 <= width {
		label = layout.Pair(label, theme.Render(kind+" ", ink, bg, false), width-2)
	}
	return theme.Render(marker, theme.Focus, bg, false) +
		theme.Render(layout.Pad(label, width-2), theme.Foreground, bg, false)
}
