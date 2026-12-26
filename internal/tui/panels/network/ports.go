package network

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Disabled rows still display their draft. Only Field exposes editable inputs.
func (p *Model) portInput(id string) *textinput.Model {
	if id == "ports.mixed" {
		return &p.Mixed
	}
	return p.Access.Inputs[id]
}

type portRequest struct{ field string }

type RandomPortResult struct {
	request *portRequest
	port    uint16
	err     error
}

func (m Editor) PortAction(ctx context.Context, id string, animate func(string, bool)) (bool, tea.Cmd) {
	p := m.Panel
	field, toggle := strings.CutSuffix(id, ".toggle")
	if !toggle {
		var random bool
		field, random = strings.CutSuffix(id, ".random")
		if !random {
			return false, nil
		}
	}
	enabled, exists := p.Access.portEnabled[field]
	if !exists || !slices.Contains(p.visibleProxyFields(), field) || p.StagingTerminalPort() && field != "ports.mixed" {
		return true, nil
	}
	kind := portKinds[field]
	if toggle {
		input := p.portInput(field)
		n, err := strconv.ParseUint(strings.TrimSpace(input.Value()), 10, 16)
		if err != nil || n == 0 {
			// Invalid text cannot become an uneditable saved value.
			previous, _ := p.Current.ProxyPort(kind)
			n = uint64(previous)
		}
		input.SetValue(strconv.Itoa(int(n)))
		input.CursorEnd()
		p.fieldEdited(field, input)
		p.Access.portEnabled[field] = !enabled
		p.Focus = id
		animate(id, !enabled)
		return true, nil
	}
	if !enabled {
		return true, nil
	}
	// Include other pending edits and any listeners hidden by the terminal
	// shortcut. A newer request or edit invalidates this result.
	draft, _ := m.PortProposal()
	request := &portRequest{field: field}
	p.Access.randomPort = request
	p.Focus, p.Reveal = id, true
	return true, func() tea.Msg {
		port, err := draft.RandomProxyPort(ctx, kind)
		return RandomPortResult{request, port, err}
	}
}

func (m Editor) AcceptRandomPort(result RandomPortResult) {
	p := m.Panel
	if !p.Open || p.Kind != "proxy" || p.Step != "edit" || result.request == nil || result.request != p.Access.randomPort {
		return
	}
	p.Access.randomPort = nil
	if result.err != nil {
		p.Problem = layout.Clean(m.Locale.Error(result.err))
		return
	}
	id := result.request.field
	input := p.Field(id)
	if input != nil {
		input.SetValue(strconv.Itoa(int(result.port)))
		input.CursorEnd()
		p.fieldEdited(id, input)
	}
}

const minPortInputWidth = 10 // Five digits, cursor, padding and both borders.

func (m Editor) portActions(id string, available int) layout.Block {
	p := m.Panel
	random, toggle := id+".random", id+".toggle"
	focus := p.PointerFocus.Keyboard(p.Focus)
	enabled := p.Access.portEnabled[id]
	shuffle := widget.Button(m.Rows.Icons.Glyph(widget.IconShuffle), widget.ButtonOptions{
		Kind: widget.ButtonInlineIcon, Surface: theme.ModalBackground, Plain: m.Rows.Plain,
		Focused: focus == random, Hovered: m.Rows.Hover == random || focus == random, Disabled: !enabled,
	})
	width := ansi.StringWidth(shuffle)
	var actions layout.Block
	if enabled {
		actions.Targets = append(actions.Targets, layout.Region{ID: random, W: width, H: 1}.WithTooltip("access.randomPort"))
	}
	opts := m.Rows.SwitchStyle
	// Standalone controls share the dialog surface even under the pointer.
	opts.Surface, opts.Focused = theme.ModalBackground, focus == toggle
	if available-width == 5 {
		// At 24 columns keep the focus marker and omit its spacer.
		opts.Width = 5
	}
	if m.Rows.Position != nil {
		opts.Position = m.Rows.Position(toggle)
	}
	face := widget.Switch{On: enabled}.View(opts)
	actions.Lines = []string{shuffle + face}
	actions.Targets = append(actions.Targets, layout.Region{ID: toggle, X: width, W: ansi.StringWidth(face), H: 1, Switch: true})
	return actions
}

func (m Editor) portRow(d *modal.Document, id string, framed bool) {
	actions := m.portActions(id, d.Width-minPortInputWidth)
	available := d.Width - ansi.StringWidth(actions.Lines[0])
	gap := 0
	if framed {
		gap = 2
	}
	// The input keeps five digits plus a separate cursor cell. Short labels
	// keep the same control columns in a 40-column terminal.
	inputWidth := min(12, max(minPortInputWidth, available-17-gap), available)
	captionWidth := available - inputWidth - gap
	label := m.Locale.T(AccessKey(id))
	if captionWidth < 17 {
		label = m.Locale.T(AccessKey(id) + ".short")
	} else if framed {
		label = "  " + label
	}
	stacked := captionWidth < 10+m.Rows.Icons.SlotWidth(widget.TooltipIcon)
	if stacked {
		captionWidth = d.Width
	}
	ink := theme.Muted
	if m.Panel.ProxyFieldError(id) != "" {
		ink = theme.Error
	} else if m.Panel.Focus == id {
		ink = theme.Accent
	}
	label = theme.Render(label, ink, theme.ModalBackground, false)
	var caption layout.Block
	if tip := m.proxyPortTooltip(id); tip.Text != "" {
		caption = m.Rows.Icons.TooltipLabel(tip, label, theme.ModalBackground, captionWidth, m.Rows.Hover, false, true)
	} else {
		caption.Lines = []string{label}
	}
	input := m.accessInputBlock(id, inputWidth, !framed)
	if stacked {
		captionWidth, gap = 0, available-inputWidth
	}
	fields := widget.FieldLayout{Offset: captionWidth, Width: inputWidth}
	row := 0
	if framed {
		row = 1
	}
	aligned := layout.Block{Lines: make([]string, row)}
	aligned.Append(actions)
	controls := widget.Join(gap, input, aligned)
	AppendAccessFields(d, 0, fields.Place(caption, controls, row))
}
