package overview

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type overviewControlButton struct {
	id, label string
	enabled   bool
}

func overviewTextBlock(lines []string, width int) layout.Block {
	var b layout.Block
	for _, line := range lines {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(line, max(1, width)), "\n")...)
	}
	return b
}

func overviewButton(o View, button overviewControlButton, kind components.ButtonKind) string {
	options := o.buttonOptions(button.id, kind, theme.Panel)
	options.Disabled = !button.enabled
	options.Compact = kind == components.ButtonIcon
	return components.Button(button.label, options)
}

// A navigation heading is one keyboard stop. Only the title and chevron
// change emphasis, even when other controls share the line.
const headingLinkSpace = 3 // two spaces and a chevron

func overviewLinkHeading(o View, width int, title, detail, id string) layout.Block {
	if id == "" {
		return overviewTextBlock([]string{overviewHeading(o, title) + detail}, width)
	}
	color, arrowColor, arrow := theme.Foreground, theme.Accent, "›"
	focused, hovered := o.PointerFocus.Keyboard(o.Focus) == id, o.Hover == id
	if focused {
		color, arrowColor = theme.Focus, theme.Focus
	} else if hovered {
		color, arrowColor = theme.Accent, theme.ButtonAccentHoverForeground
	}
	if o.Monochrome && (focused || hovered) {
		arrow = "❯"
	}
	label := lipgloss.NewStyle().Bold(true).Underline(focused).Render(title)
	line := theme.Render(label, color, theme.Panel, o.Dim) + detail
	line = layout.Pad(line, width-1) + theme.Render(arrow, arrowColor, theme.Panel, o.Dim)
	return layout.Block{Lines: []string{line}, Targets: []layout.Region{{ID: id, W: width, H: 1}}}
}

func overviewLabelSlot(o View, width int, label, face, id string, rightAlignWrapped bool) layout.Block {
	width = max(1, width)
	value := layout.Crop(face, width)
	buttonWidth := ansi.StringWidth(value)
	b := overviewTextBlock([]string{label}, width)
	x, y := 0, len(b.Lines)
	if gap := width - ansi.StringWidth(label) - buttonWidth; gap >= 2 {
		x, y = width-buttonWidth, 0
		b.Lines[0] = label + theme.Render(strings.Repeat(" ", gap), theme.Foreground, theme.Panel, o.Dim) + value
	} else {
		if rightAlignWrapped {
			x = width - buttonWidth
		}
		b.Lines = append(b.Lines, strings.Repeat(" ", x)+value)
	}
	if id != "" && buttonWidth > 0 {
		b.Targets = append(b.Targets, layout.Region{ID: id, X: x, Y: y, W: buttonWidth, H: 1})
	}
	return b
}

func overviewInnerWidth(width int) int {
	if width < 4 {
		return max(1, width)
	}
	return max(1, width-4)
}

func (o View) overviewPairedBodyHeight(heading layout.Block) int {
	return max(0, o.overviewCardHeight-len(heading.Lines)-3)
}

func overviewHeading(o View, title string) string {
	return theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.Foreground, theme.Panel, o.Dim)
}

func overviewEmptyPanel(o View, width int, heading, notice layout.Block, minBodyHeight int) cardBlock {
	body := layout.Center(notice, overviewInnerWidth(width), max(len(notice.Lines), minBodyHeight))
	card := overviewPanel(o, width, heading, body, nil)
	card.emptyBodyY = len(card.Lines) - len(body.Lines) - 1
	return card
}

func overviewPanel(o View, width int, heading, content layout.Block, footer *layout.Block, rows ...layout.RowArea) cardBlock {
	b := cardBlock{Block: heading}
	left, top := 2, 1
	if width < 4 {
		left, top = 0, 0
	}
	if !o.compactSummary {
		b.Blank()
	}
	bodyY := top + len(b.Lines)
	b.Append(content)
	if footer != nil {
		b.footerY = top + len(b.Lines)
		b.Append(*footer)
	}
	b.Lines = overviewSurface(b.Lines, width, len(b.Lines)+2, o)
	b.highlightBodyRows(o, width, bodyY, content, rows)
	visible := b.Targets[:0]
	for _, target := range b.Targets {
		target.X += left
		target.Y += top
		if target, ok := layout.Clip(target, 0, 0, width, len(b.Lines)); ok {
			visible = append(visible, target)
		}
	}
	b.Targets = visible
	return b
}

func (card *cardBlock) highlightBodyRows(o View, width, top int, body layout.Block, rows []layout.RowArea) {
	if len(rows) == 0 || width < 5 || o.PlainButtons || o.Monochrome || o.Dim {
		return
	}
	for i := range rows {
		row := &rows[i]
		row.Y += top
		row.W = width
		for y := row.Y; y < row.Y+row.H; y++ {
			card.Lines[y] = theme.Render("  "+body.Lines[y-top]+"  ", theme.Foreground, row.Surface, false)
		}
	}
	layout.ExtendHighlights(card.Lines, rows, theme.Panel)
}

type overviewControl struct {
	face, id string
}

// Place a face and its per-line hit regions together. Very narrow cards wrap the label
// independently of the two-cell focus marker, so tabbing never reflows a row.
func (c overviewControl) place(b *layout.Block, x, y, width int) {
	available := width - x
	lines := []string{c.face}
	if cells := ansi.StringWidth(c.face); cells > available {
		gutter := min(2, max(0, available-2))
		marker := ansi.Cut(c.face, 2-gutter, 2)
		lines = overviewTextBlock([]string{ansi.Cut(c.face, 2, cells)}, available-gutter).Lines
		for i, line := range lines {
			lines[i] = marker + line
			marker = strings.Repeat(" ", gutter)
		}
	}
	for i, line := range lines {
		if y+i == len(b.Lines) {
			b.Blank()
		}
		b.Lines[y+i] = layout.Pad(b.Lines[y+i], x) + line
		if cells := ansi.StringWidth(line); c.id != "" && cells > 0 {
			b.Targets = append(b.Targets, layout.Region{ID: c.id, X: x, Y: y + i, W: cells, H: 1})
		}
	}
}

func (o View) Switch(id string) (components.Switch, bool) {
	switch id {
	case "core.toggle":
		control, _ := o.coreStatus()
		return control.Toggle, true
	case "system.toggle":
		return o.network().DesktopStatus().Toggle, true
	case "terminal.toggle":
		return o.network().TerminalStatus().Toggle, true
	case "tun.toggle":
		return o.network().TUNStatus().Toggle, true
	default:
		return components.Switch{}, false
	}
}

func (o View) switchOptions(id, surface string) components.SwitchOptions {
	var position *float64
	if o.SwitchPosition != nil {
		position = o.SwitchPosition(id)
	}
	return components.SwitchOptions{
		Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id && o.OpenSelect == "", Dim: o.Dim,
		Capsule: o.Shape == components.ShapeCapsule, Plain: o.PlainSwitches || o.PlainButtons, Position: position,
	}
}
