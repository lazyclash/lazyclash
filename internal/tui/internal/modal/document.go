// Package modal lays out shared dialog documents, controls and confirmations.
package modal

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Action struct{ ID, Label string }

// Document holds one frame of a scrollable modal body. Targets stay in
// document coordinates until the caller applies the final viewport offset.
type Document struct {
	Decorations  *widget.Decorations
	Icons        widget.Icons
	Pointer      widget.PointerFocus
	Locale       i18n.Localizer
	Lines        []string
	optionalGaps []int
	Targets      []layout.Region
	Width        int
	Hover        string
	Plain        bool
	Busy         bool
	Disabled     func(string) bool

	// End of the focused row, including any caption below its input.
	FocusedRowEnd int
	// Framed option list in document coordinates, before viewport clipping.
	OptionList layout.Region
}

func (d *Document) Line(s string) {
	d.Lines = append(d.Lines, strings.Split(layout.Wrap(s, d.Width), "\n")...)
}

func (d *Document) Blank() { d.Lines = append(d.Lines, "") }

func (d *Document) Working(frame, message string) {
	d.Line(d.Decorations.Spinner(frame+" ", theme.Accent) + message)
}

func (d *Document) Label(s string) {
	d.Line(theme.Render(lipgloss.NewStyle().Bold(true).Render(s), theme.Foreground, theme.ModalBackground, false))
}

func (d *Document) Control(id, label, focused string, kind widget.ButtonKind) {
	blocked := d.Disabled != nil && d.Disabled(id)
	value := widget.ButtonWithin(d.Width, label, widget.ButtonOptions{Decorations: d.Decorations,
		Kind: kind, Surface: theme.ModalBackground, Focused: id == d.Pointer.Keyboard(focused), Hovered: id == d.Hover,
		Disabled: blocked && !d.Busy, Busy: blocked && d.Busy, Plain: d.Plain,
	})
	y := len(d.Lines)
	d.Lines = append(d.Lines, layout.Crop(value, d.Width))
	if !blocked {
		d.Targets = append(d.Targets, layout.Region{ID: id, Y: y, W: min(d.Width, ansi.StringWidth(value)), H: 1})
	}
}

func (d *Document) Field(id string, label widget.InputLabel, input *textinput.Model, focus, clearGlyph string, minControl int) {
	if len(d.Lines) > 0 && d.Lines[len(d.Lines)-1] != "" {
		d.Blank()
	}
	columns := widget.NewFieldLayout(d.Width, minControl, d.Icons, label)
	columns.Width = min(columns.Width, widget.MaxInputWidth)
	if id == focus {
		if !input.Focused() {
			input.Focus()
		}
	} else if input.Focused() {
		input.Blur()
	}
	blocked := d.Disabled != nil && d.Disabled(id)
	label.Hover = d.Hover
	field := columns.Input(input, widget.InputOptions{Decorations: d.Decorations,
		ID: id, ClearID: id + ".clear", ClearGlyph: clearGlyph,
		ClearHovered: d.Hover == id+".clear", ClearFocused: focus == id+".clear",
		Focused: id == focus, Hovered: id == d.Hover, Invalid: input.Err != nil, Disabled: blocked,
	}, label)
	for _, hit := range field.Targets {
		hit.Y += len(d.Lines)
		d.Targets = append(d.Targets, hit)
	}
	d.Lines = append(d.Lines, field.Lines...)
}

func (d *Document) Pair(label, value string) {
	d.Line(theme.Render(label+": ", theme.Muted, theme.ModalBackground, false) + theme.Render(layout.Clean(value), theme.Foreground, theme.ModalBackground, false))
}

func (d *Document) PreferGap() {
	if y := len(d.Lines); y > 0 && d.Lines[y-1] != "" {
		d.optionalGaps = append(d.optionalGaps, y)
	}
}

// Leave space around controls and above the footer only when the complete
// document fits. Focus and hover never change the amount of space used.
func (d *Document) SpaceControls(spare int, leadingGap bool) {
	if spare <= 0 {
		return
	}
	var gaps []int
	for _, hit := range d.Targets {
		if !hit.ControlRow {
			continue
		}
		if (hit.Y == 0 && leadingGap) || (hit.Y > 0 && hit.Y <= len(d.Lines) && d.Lines[hit.Y-1] != "") {
			gaps = append(gaps, hit.Y)
		}
		end := hit.Y + hit.H
		if end == len(d.Lines) || end >= 0 && end < len(d.Lines) && d.Lines[end] != "" {
			gaps = append(gaps, end)
		}
	}
	slices.Sort(gaps)
	gaps = slices.Compact(gaps)
	// Space related readouts as a group, after controls and the footer.
	if len(d.optionalGaps) > 0 && len(gaps)+len(d.optionalGaps) < spare {
		gaps = append(gaps, d.optionalGaps...)
		slices.Sort(gaps)
		gaps = slices.Compact(gaps)
	}
	if len(gaps) == 0 || len(gaps) > spare {
		return
	}
	d.Lines, d.Targets = slices.Clone(d.Lines), slices.Clone(d.Targets)
	for _, y := range slices.Backward(gaps) {
		d.Lines = slices.Insert(d.Lines, y, "")
		for i := range d.Targets {
			if d.Targets[i].Y >= y {
				d.Targets[i].Y++
			}
		}
		if d.FocusedRowEnd > y {
			d.FocusedRowEnd++
		}
		if d.OptionList.Y >= y {
			d.OptionList.Y++
		}
	}
}

// Short readouts share the right edge of the switches and disclosure rows.
// Long values can take multiple lines without truncating the diagnosis.
func (d *Document) Value(label, value string) {
	d.PreferGap()
	value = layout.Clean(value)
	if ansi.StringWidth(label)+2+ansi.StringWidth(value) > d.Width {
		d.ReviewRow(label, value)
		return
	}
	d.Lines = append(d.Lines, layout.Pair(theme.Render(label, theme.Muted, theme.ModalBackground, false), value, d.Width))
}

func (d *Document) Hint(text string) {
	d.Line(theme.Render(text, theme.Muted, theme.ModalBackground, false))
}

// Wrap each column independently so multi-line changes keep their label.
func (d *Document) ReviewRow(label, value string) {
	value = layout.Clean(value)
	if d.Width < 48 {
		d.Line(theme.Render(label, theme.Muted, theme.ModalBackground, false))
		for _, line := range layout.WrapTokens(value, d.Width-2) {
			d.Lines = append(d.Lines, "  "+line)
		}
		return
	}
	labelWidth := min(27, d.Width/3)
	labels := strings.Split(layout.Wrap(label, labelWidth), "\n")
	values := layout.WrapTokens(value, d.Width-labelWidth-2)
	for i := range max(len(labels), len(values)) {
		var left, right string
		if i < len(labels) {
			left = labels[i]
		}
		if i < len(values) {
			right = values[i]
		}
		d.Lines = append(d.Lines, theme.Render(layout.Pad(left, labelWidth), theme.Muted, theme.ModalBackground, false)+"  "+right)
	}
}
