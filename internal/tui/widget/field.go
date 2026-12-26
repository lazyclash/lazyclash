package widget

import (
	"image"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// InputLabel describes a persistent caption. Only hints and defaults belong
// in the editor's placeholder.
type InputLabel struct {
	Text, Unit string
	Required   bool
	Tooltip    layout.Tooltip
	Hover      string
}

func (l InputLabel) hasHelp() bool {
	return l.Tooltip.Text != "" || l.Tooltip.MessageKey != ""
}

// FieldLayout measures a whole group in terminal cells. Width is the space
// for each control. Offset is zero when captions go above their controls.
type FieldLayout struct {
	Offset, Width int
	icons         Icons
	required      bool
}

// TextFieldWidth leaves 36 text cells for an address, plus the frame, cursor
// and clear action. Short values such as ports can use a smaller minimum.
const TextFieldWidth = 36 + 7

func NewFieldLayout(width, minControl int, icons Icons, labels ...InputLabel) FieldLayout {
	f := FieldLayout{Width: max(1, width), icons: icons}
	captionWidth := 0
	for _, label := range labels {
		w := ansi.StringWidth(label.Text)
		if label.hasHelp() {
			w += 1 + icons.SlotWidth(TooltipIcon)
		}
		captionWidth = max(captionWidth, w)
		f.required = f.required || label.Required
	}
	if f.required {
		captionWidth += 2
	}
	const gap = 2
	if offset := captionWidth + gap; width-offset >= minControl {
		f.Offset, f.Width = offset, width-offset
	}
	return f
}

// Place aligns a caption with the control's text row, keeping pointer targets
// in the same coordinate system as the rendered cells.
func (f FieldLayout) Place(caption, control layout.Block, row int) layout.Block {
	// The help icon has its own target before the editor. The caption is
	// reachable by pointer without adding a second keyboard stop.
	width := 0
	for y, line := range caption.Lines {
		for _, hit := range caption.Targets {
			if hit.Y == y && hit.TooltipOnly() {
				line = ansi.Cut(line, 0, hit.X)
			}
		}
		width = max(width, ansi.StringWidth(strings.TrimRight(ansi.Strip(line), " ")))
	}
	y := row
	if f.Offset == 0 {
		y = -len(caption.Lines)
	}
	// The editor or selector starts at the block origin. Its clear button
	// and any actions to the right or underneath have separate hit areas.
	for i := range control.Targets {
		if hit := &control.Targets[i]; hit.X == 0 && hit.Y == 0 {
			hit.InputLabel = image.Rect(-f.Offset, y, width-f.Offset, y+len(caption.Lines))
			break
		}
	}
	if f.Offset == 0 {
		caption.Append(control)
		return caption
	}
	left := layout.Block{Lines: make([]string, row)}
	left.Append(caption)
	left.Lines[row] = layout.Pad(left.Lines[row], f.Offset)
	return Join(0, left, control)
}

// Below indents feedback and completions in place to match the editor.
func (f FieldLayout) Below(lines []string) []string {
	if f.Offset > 0 {
		pad := strings.Repeat(" ", f.Offset)
		for i := range lines {
			lines[i] = pad + lines[i]
		}
	}
	return lines
}

func (f FieldLayout) Input(input *textinput.Model, o InputOptions, label InputLabel) layout.Block {
	o.Width, o.Icons = f.Width, f.icons
	if o.Surface == "" && !o.FieldFace {
		o.Surface = theme.ModalBackground
	}
	if label.Unit != "" {
		unit := layout.Block{Lines: []string{theme.Render(label.Unit, theme.Muted, o.Surface, false)}}
		if len(o.Trailing.Lines) > 0 {
			unit = Join(1, unit, o.Trailing)
		}
		o.Trailing = unit
	}
	focused := o.Focused || input.Focused() || o.ClearFocused
	color := theme.Muted
	if o.Invalid {
		color = theme.Error
	} else if focused {
		color = theme.Accent
	}
	if label.Tooltip.Owner == "" {
		label.Tooltip.Owner = o.ID
	}
	row, surface := 1, o.Surface
	if o.Compact || o.FieldFace {
		row = 0
	}
	if o.FieldFace {
		surface = theme.Panel
	}
	title := f.Caption(label, color, surface, false)
	return f.Place(title, renderInput(input, o), row)
}

// Caption keeps help next to its label. Place pads the whole caption so
// controls align even when their labels have different lengths.
func (f FieldLayout) Caption(label InputLabel, color, surface string, dim bool) layout.Block {
	text := theme.Render(label.Text, color, surface, dim)
	if label.Required {
		text = theme.Render("* ", theme.Error, surface, dim) + text
	} else if f.required && f.Offset > 0 {
		text = "  " + text
	}
	width := f.Width
	if f.Offset > 0 {
		width = f.Offset
	}
	if label.hasHelp() {
		return f.icons.TooltipLabel(label.Tooltip, text, surface, width, label.Hover, dim, true)
	}
	return layout.Block{Lines: strings.Split(layout.Wrap(text, width), "\n")}
}
