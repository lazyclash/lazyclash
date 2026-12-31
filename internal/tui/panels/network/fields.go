package network

import (
	"cmp"
	"image"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m Editor) accessInputBlock(id string, width int, compact bool) layout.Block {
	p := m.Panel
	input := p.Field(id)
	if p.Kind == "proxy" && input == nil {
		saved := p.portInput(id)
		saved.Blur()
		lines := m.Shape.Decorations.InputFrame([]string{saved.Value()}, width, theme.Disabled, theme.ModalBackground)
		if compact {
			lines = lines[1:2]
		}
		return layout.Block{Lines: lines}
	}
	options := m.accessInputOptions(id, width)
	options.ClearID, options.Compact = "", compact
	*input = widget.PrepareInput(*input, widget.InputTextWidth(width, 0, false), theme.ModalBackground, input.Err != nil)
	return widget.Input(*input, options)
}

func (m Editor) accessInputOptions(id string, width int) widget.InputOptions {
	p := m.Panel
	input := p.Field(id)
	if p.Focus == id {
		input.Focus()
	} else {
		input.Blur()
	}
	return widget.InputOptions{Decorations: m.Shape.Decorations,
		ID: id, Icons: m.Rows.Icons, ClearID: id + ".clear", Width: width, Surface: theme.ModalBackground,
		Focused: p.Focus == id, Hovered: m.Rows.Hover == id, Invalid: input.Err != nil,
		ClearFocused: p.Focus == id+".clear", ClearHovered: m.Rows.Hover == id+".clear",
	}
}

func (m Editor) accessFieldBlock(id, label string, columns widget.FieldLayout) layout.Block {
	p := m.Panel
	options := m.accessInputOptions(id, columns.Width)
	options.Compact = id == BindAddressID && m.Height < 22
	if id == BindAddressID && len(p.Access.BindMenu.items) > 0 {
		arrow := m.Rows.Icons.SelectGlyph(widget.SelectIcon(p.Access.BindMenu.Open))
		trigger := widget.Button(arrow, widget.ButtonOptions{Decorations: m.Shape.Decorations,
			Kind: widget.ButtonIcon, TextColor: theme.Accent, IconHoverColor: theme.ButtonAccentHoverForeground,
			Focused: p.PointerFocus.Keyboard(p.Focus) == BindMenuID, Hovered: m.Rows.Hover == BindMenuID,
			Compact: true, Surface: theme.ModalBackground, Plain: m.Rows.Plain,
		})
		trailingWidth := ansi.StringWidth(trigger)
		options.Trailing = layout.Block{
			Lines:   []string{trigger},
			Targets: []layout.Region{layout.Region{ID: BindMenuID, W: trailingWidth, H: 1}.WithTooltip("access.bindChoose")},
		}
	}
	return columns.Input(p.Field(id), options, widget.InputLabel{
		Text: label, Tooltip: m.accessFieldTip(id), Hover: m.Rows.Hover,
	})
}

var ControllerYAMLKeys = map[string]string{
	"ports.address": "external-controller", "ports.secret": "secret", "ports.https": "external-controller-tls",
	"ports.cert": "tls.certificate", "ports.key": "tls.private-key",
	"ports.origins": "external-controller-cors.allow-origins", "ports.private": "external-controller-cors.allow-private-network",
	"ports.mark": "external-controller-routing-mark", "ports.doh": "external-doh-server",
}

func (m Editor) accessFieldTip(id string) layout.Tooltip {
	help := ControllerYAMLKeys[id]
	if id == ControlEnabledID {
		help = m.Locale.T("access.controlEnabled.tooltip")
	}
	if id == AllowLANID {
		help = m.Locale.T("access.allowLAN.tooltip")
	}
	if id == "terminal.default" {
		help = m.Locale.T("network.terminalConfig.defaultHelp")
	}
	return layout.Tooltip{Owner: id, Text: help, HasConfigKey: id == AllowLANID}
}

func (m Editor) accessFieldLabel(id, label string, width int) layout.Block {
	tip := m.accessFieldTip(id)
	if tip.Text == "" {
		return layout.Block{Lines: strings.Split(layout.Wrap(theme.Render(label, theme.Foreground, theme.ModalBackground, false), width), "\n")}
	}
	return m.Rows.TooltipLabel(tip, label, theme.ModalBackground, width)
}

func AppendAccessFields(d *modal.Document, gap int, fields ...layout.Block) {
	row := widget.Join(gap, fields...)
	for _, hit := range row.Targets {
		hit.Y += len(d.Lines)
		d.Targets = append(d.Targets, hit)
	}
	d.Lines = append(d.Lines, row.Lines...)
}

func (m Editor) AccessFields(d *modal.Document) {
	switch m.Panel.Kind {
	case "lan", "rules":
		m.drawNetworkAccess(d)
		if m.Panel.Kind == "lan" {
			m.accessLinks(d)
		}
	case "auth":
		m.proxyAuthEdit(d)
	case "proxy":
		d.Line(theme.Render(m.Locale.T("access.proxyHint"), theme.Muted, theme.ModalBackground, false))
		d.Blank()
		fields := m.Panel.visibleProxyFields()
		framed := d.Width >= 48 && m.Height >= 32
		m.accessPortGroup(d, m.Locale.T("access.standard"), fields[:3], framed)
		if len(fields) > 3 {
			d.Blank()
			if framed && m.Height >= 33 {
				d.Blank()
			}
			m.accessPortGroup(d, m.Locale.T("access.transparent"), fields[3:], framed)
		}
		if m.Height >= 22 {
			d.Blank()
		}
		m.savedProxyAddress(d)
	case "control":
		m.accessControlFields(d)
	}
}

func (m Editor) proxyPortTooltip(id string) layout.Tooltip {
	key := AccessKey(id) + ".tooltip"
	switch id {
	case "ports.mixed", "ports.socks":
	case "ports.redir", "ports.tproxy":
		if !m.Panel.proxyPortPlatformKnown() {
			key += ".unknownPlatform"
		}
	default:
		return layout.Tooltip{}
	}
	return layout.Tooltip{Owner: id, Text: m.Locale.T(key)}
}

func (m Editor) accessPortGroup(d *modal.Document, title string, ids []string, framed bool) {
	line := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.Accent, theme.ModalBackground, false)
	if n := d.Width - ansi.StringWidth(title); n > 2 {
		line += theme.Render("  "+strings.Repeat("─", n-2), theme.Divider, theme.ModalBackground, false)
	}
	d.Lines = append(d.Lines, layout.Crop(line, d.Width))
	if m.Height >= 22 {
		d.Blank()
	}
	for i, id := range ids {
		m.portRow(d, id, framed)
		if message := m.Panel.ProxyFieldError(id); message != "" {
			d.Lines = append(d.Lines, strings.Split(lipgloss.NewStyle().Width(d.Width).Align(lipgloss.Right).Foreground(lipgloss.Color(theme.Error)).Render(message), "\n")...)
		}
		if id == m.Panel.Focus || strings.HasPrefix(m.Panel.Focus, id+".") {
			d.FocusedRowEnd = len(d.Lines)
		}
		if !framed && m.Height >= 24 && i+1 < len(ids) {
			d.Blank()
		}
	}
}

func (m Editor) ControlSwitch(d *modal.Document, id, label string, on bool) {
	row := m.Rows.Switch(id, label, d.Width, widget.Switch{On: on}, d.Pointer.Keyboard(m.Panel.Focus), m.accessFieldTip(id))
	AppendAccessFields(d, 0, row)
}

func (m Editor) accessControlFields(d *modal.Document) {
	p := m.Panel
	d.Disabled = func(id string) bool {
		return id == "ports.save" && !p.controlDraftChanged()
	}
	private := p.Access.Private
	var saved map[string]string
	if !p.Access.ControlEnabled {
		saved = accessValues(p.Current)
		saved["ports.secret"] = p.Access.SavedSecret
		private = p.Current.AllowPrivateNetwork
		saved["ports.private"] = m.Locale.T("dashboard.control.off")
		if private {
			saved["ports.private"] = m.Locale.T("dashboard.control.on")
		}
	}
	value := func(id string) string {
		if input := p.Field(id); input != nil {
			return input.Value()
		}
		if area := p.Textarea(id); area != nil {
			return area.Value()
		}
		return saved[id]
	}
	// Expanding a section must not shift the other editors. Leave space for a
	// 48-character key even if its actions need to move below the frame.
	var labels []widget.InputLabel
	for _, id := range []string{"ports.address", "ports.secret", "ports.https", "ports.cert", "ports.key", "ports.mark", "ports.doh"} {
		labels = append(labels, widget.InputLabel{Text: m.Locale.T(AccessKey(id)), Tooltip: m.accessFieldTip(id)})
	}
	columns := widget.NewFieldLayout(d.Width, 48+7, m.Rows.Icons, labels...)
	var keyActions layout.Block
	if p.Access.ControlEnabled {
		random := m.TextAction(RandomSecretID, m.Locale.T("access.random"), theme.Accent, !m.Busy)
		keyActions = widget.Join(1, random, m.accessCopyButton("ports.copyControlSecret"))
		// Reserve the same action column for all editors, including file paths.
		if available := columns.Width - 1 - ansi.StringWidth(keyActions.Lines[0]); available >= 24 {
			columns.Width = available
		}
	}
	field := func(id string) layout.Block {
		label := m.Locale.T(AccessKey(id))
		if p.Access.ControlEnabled {
			return m.accessFieldBlock(id, label, columns)
		}
		block := m.accessFieldLabel(id, label, d.Width)
		display := cmp.Or(saved[id], m.Locale.T("access.unset"))
		for line := range strings.SplitSeq(display, "\n") {
			block.Lines = append(block.Lines, strings.Split(layout.Wrap(theme.Render(layout.Clean(line), theme.Muted, theme.ModalBackground, false), d.Width), "\n")...)
		}
		return block
	}
	copyField := func(id, copyID string) {
		if p.Access.ControlEnabled {
			action := keyActions
			if id != "ports.secret" {
				action = m.accessCopyButton(copyID)
			}
			m.accessControlCopyField(d, id, columns, action)
			return
		}
		AppendAccessFields(d, 0, field(id))
		if p.CanCopyAccessValue(copyID) {
			AppendAccessFields(d, 0, m.accessCopyButton(copyID))
		}
	}
	section := func(id, summary string) bool {
		d.Blank()
		expanded := p.Access.Sections[id]
		if expanded {
			summary = ""
		}
		m.Rows.Disclosure(d, id, m.Locale.T(AccessKey(id)), summary, expanded, m.Panel.Focus)
		return expanded
	}
	m.ControlSwitch(d, ControlEnabledID, m.Locale.T(AccessKey(ControlEnabledID)), p.Access.ControlEnabled)
	if !p.Access.ControlEnabled {
		d.Line(theme.Render(m.Locale.T("access.controlReadOnly"), theme.Muted, theme.ModalBackground, false))
	}
	d.Blank()
	copyField("ports.address", "ports.copyHTTPControl")
	copyField("ports.secret", "ports.copyControlSecret")
	if section("ports.tlsSection", cmp.Or(strings.TrimSpace(value("ports.https")), m.Locale.T("access.unset"))) {
		copyField("ports.https", "ports.copyHTTPSControl")
		AppendAccessFields(d, 0, field("ports.cert"))
		AppendAccessFields(d, 0, field("ports.key"))
	}
	origins := 0
	allOrigins := false
	for line := range strings.SplitSeq(value("ports.origins"), "\n") {
		if origin := strings.TrimSpace(line); origin != "" {
			origins++
			allOrigins = allOrigins || origin == "*"
		}
	}
	cors := m.Locale.T("access.originCount", origins)
	if allOrigins {
		cors = "*"
	} else if origins == 1 {
		cors = m.Locale.T("access.oneOrigin")
	}
	if private {
		cors += " · " + m.Locale.T("access.private")
	}
	if section("ports.corsSection", cors) {
		if p.Access.ControlEnabled {
			AppendAccessFields(d, 0, m.accessFieldLabel("ports.origins", m.Locale.T("access.origins"), d.Width))
			m.Textarea(d, "ports.origins", false)
			m.ControlSwitch(d, "ports.private", m.Locale.T("access.private"), p.Access.Private)
		} else {
			AppendAccessFields(d, 0, field("ports.origins"))
			AppendAccessFields(d, 0, field("ports.private"))
		}
	}
	var advanced []string
	if mark := strings.TrimSpace(value("ports.mark")); mark != "" && mark != "0" {
		advanced = append(advanced, m.Locale.T("access.markSummary", mark))
	}
	if path := strings.TrimSpace(value("ports.doh")); path != "" {
		advanced = append(advanced, "DoH "+path)
	}
	if section("ports.advancedSection", cmp.Or(strings.Join(advanced, " · "), m.Locale.T("access.unset"))) {
		AppendAccessFields(d, 0, field("ports.mark"))
		AppendAccessFields(d, 0, field("ports.doh"))
		d.Line(theme.Render(m.Locale.T("access.localHint"), theme.Muted, theme.ModalBackground, false))
	}
}

func (m Editor) accessControlCopyField(d *modal.Document, fieldID string, columns widget.FieldLayout, action layout.Block) {
	label := m.Locale.T(AccessKey(fieldID))
	// Keep the actions below the key if they would clip its current value.
	if fieldID == "ports.secret" && ansi.StringWidth(m.Panel.Field(fieldID).Value()) > widget.InputTextWidth(columns.Width, 0, true) {
		columns.Width = d.Width - columns.Offset
	}
	field := m.accessFieldBlock(fieldID, label, columns)
	gap := d.Width - columns.Offset - columns.Width - ansi.StringWidth(action.Lines[0])
	if gap < 1 {
		AppendAccessFields(d, 0, field)
		AppendAccessFields(d, columns.Offset, layout.Block{}, action)
		return
	}
	editor, _ := layout.Find(field.Targets, fieldID)
	centered := layout.Block{Lines: make([]string, editor.Y+editor.H/2)}
	centered.Append(action)
	AppendAccessFields(d, gap, field, centered)
}

func (m Editor) accessCopyButton(id string) layout.Block {
	return m.copyButton(id, "tooltip.copy", m.Panel.CanCopyAccessValue(id))
}

func (m Editor) copyButton(id, tooltip string, enabled bool) layout.Block {
	enabled = enabled && !m.Busy
	face := widget.Button(m.Rows.Icons.Glyph(widget.IconCopy), widget.ButtonOptions{
		Decorations: m.Shape.Decorations,
		Kind:        widget.ButtonIcon, Compact: true, Surface: theme.ModalBackground, Plain: m.Rows.Plain,
		Focused: m.Panel.PointerFocus.Keyboard(m.Panel.Focus) == id, Hovered: m.Rows.Hover == id, Disabled: !enabled,
	})
	button := layout.Block{Lines: []string{face}}
	if enabled {
		hit := layout.Region{ID: id, W: ansi.StringWidth(face), H: 1}
		button.Targets = []layout.Region{hit.WithTooltip(tooltip)}
	}
	return button
}

func (m Editor) TextAction(id, label, color string, enabled bool) layout.Block {
	kind := widget.ButtonText
	if color == theme.ButtonDangerForeground {
		kind = widget.ButtonFlatLabel // Keep the removal warning red on hover.
	}
	button := widget.Button(label, widget.ButtonOptions{Decorations: m.Shape.Decorations,
		Kind: kind, TextColor: color, Surface: theme.ModalBackground, Compact: true, Plain: m.Rows.Plain,
		Focused: m.Panel.PointerFocus.Keyboard(m.Panel.Focus) == id, Hovered: m.Rows.Hover == id, Disabled: !enabled,
	})
	action := layout.Block{Lines: []string{button}}
	if enabled {
		action.Targets = []layout.Region{{ID: id, W: ansi.StringWidth(button), H: 1}}
	}
	return action
}

func (p *Model) Textarea(id string) *textarea.Model {
	if p.Kind == "bypass" && (id == TerminalBypassField && !p.Access.Sections[TerminalBypassSection] ||
		id == SystemBypassField && !p.Access.Sections[SystemBypassSection]) {
		return nil
	}
	if p.Kind == "control" && !p.Access.ControlEnabled || p.Core != nil && p.Kind != DNSOverrideID && !p.Core.Enabled {
		return nil
	}
	if id == SkipAuthPrefixesID && !p.Access.Auth.hasValidAccount() {
		return nil
	}
	return p.Access.Areas[id]
}

func (m Editor) Textarea(d *modal.Document, id string, invalid bool) {
	p := m.Panel
	v := p.Textarea(id)
	edge := widget.InputBorder(p.Focus == id, m.Rows.Hover == id, invalid)
	if p.Focus == id {
		v.Focus()
	} else {
		v.Blur()
	}
	lines := widget.ModalTextarea(v, d.Width, v.Height()+2, edge, d.Decorations)
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.Width, H: len(lines), InputOffset: image.Pt(2, 1)})
	d.Lines = append(d.Lines, lines...)
}
