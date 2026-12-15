package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Keep short constraints visible during editing. If the label and rule do
// not fit together, the caller places the rule below its own input.
func fieldRule(label, rule string, width int) (string, string) {
	rule = theme.Render(rule, theme.Muted, modalBackground, false)
	left := width - ansi.StringWidth(rule)
	if ansi.StringWidth(label)+2 <= left {
		return layout.Pad(label, left) + rule, ""
	}
	return label, rule
}

func modalFeedback(message, color string, width, height int) []string {
	if message == "" || height <= 0 {
		return nil
	}
	lines := strings.Split(layout.Wrap(message, width), "\n")
	if len(lines) > height {
		lines = lines[:height]
		lines[height-1] = layout.Crop(lines[height-1]+"…", width)
	}
	for i, line := range lines {
		lines[i] = theme.Render(line, color, modalBackground, false)
	}
	return lines
}

type modalTextField struct {
	id    string
	input *textinput.Model
	label layout.Block
	below string
}

func (m *Model) newModalTextField(id string, input *textinput.Model, name, rule, help string, width int) modalTextField {
	label, below := m.modalFieldLabel(id, name, rule, help, width)
	return modalTextField{id, input, label, below}
}

func (m *Model) modalFieldLabel(id, name, rule, help string, width int) (layout.Block, string) {
	label := layout.Block{Lines: []string{name}}
	if help != "" {
		label = components.TooltipLabel(layout.Tooltip{Owner: id, Text: help}, name, modalBackground, width, m.hover, false, true)
	}
	if rule == "" {
		return label, ""
	}
	line, below := fieldRule(label.Lines[0], rule, width)
	label.Lines[0] = line
	return label, below
}

func modalFormTitle(title string, width int) layout.Block {
	heading := lipgloss.NewStyle().Bold(true).Render(layout.Crop(title, width))
	return layout.Block{Lines: []string{theme.Render(heading, theme.PageTitleForeground, modalBackground, false)}}
}

type modalTextForm struct {
	title, footer                  layout.Block
	fields                         []modalTextField
	invalid, message, messageColor string
	paths                          *pathCompletion
}

func (m *Model) renderTextForm(base string, width int, form modalTextForm) (string, []layout.Region) {
	available, inner := m.modalHeight(), width-2*components.DialogPadding
	fields, footer, invalid := form.fields, form.footer, form.invalid
	// Top padding, heading, compact inputs, actions and bottom padding.
	spare := available - 3 - len(footer.Lines) - len(fields)
	for i, field := range fields {
		spare -= len(field.label.Lines)
		if field.id == invalid && form.message != "" {
			fields[i].below = ""
		} else if field.below != "" {
			spare--
		}
	}
	// A save failure belongs above the actions. On the shortest terminals
	// let it take the place of a secondary rule before hiding the form.
	if form.message != "" && spare == 0 && fields[0].below != "" {
		fields[0].below = ""
		spare++
	}
	if spare < 0 || spare == 0 && form.message != "" {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	feedback := modalFeedback(form.message, form.messageColor, inner, spare)
	spare -= len(feedback)
	headerDivider := spare > 0
	if headerDivider {
		spare--
	}
	compact := spare < 2*len(fields)
	if !compact {
		spare -= 2 * len(fields)
	}
	var body layout.Block
	for i, field := range fields {
		if i > 0 && spare > 1 {
			body.Blank()
			spare--
		}
		body.Append(field.label)
		failed := form.message != "" && field.id == invalid
		body.Append(m.textFormField(field.id, field.input, inner, compact, failed))
		if field.below != "" {
			body.Lines = append(body.Lines, field.below)
		}
		if failed {
			body.Lines = append(body.Lines, feedback...)
		}
	}
	if invalid == "" {
		body.Lines = append(body.Lines, feedback...)
	}
	if form.paths != nil && spare > 0 {
		matches := form.paths.view(inner, min(8, max(1, spare-1)), m.locale)
		body.Lines = append(body.Lines, matches...)
		spare -= len(matches)
	}
	bodyY := 2
	if headerDivider {
		bodyY++
	}
	if spare > 0 {
		body.Blank()
	}
	y := bodyY + len(body.Lines)
	surface := m.newModalSurface(width, y+len(footer.Lines)+1)
	hits := surface.PutBlock(components.DialogPadding, 1, form.title)
	if headerDivider {
		surface.Divider(2)
	}
	hits = append(hits, surface.PutBlock(components.DialogPadding, bodyY, body)...)
	if spare > 0 {
		surface.Divider(y - 1)
	}
	hits = append(hits, surface.PutBlock(components.DialogPadding, y, footer)...)
	return surface.Render(base), hits
}
