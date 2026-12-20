package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type clientPreferenceFieldSpec struct {
	key, label, rule, help string
}

func (m *Model) clientPreferenceFieldSpec(key preferences.ClientSetting) clientPreferenceFieldSpec {
	spec := clientPreferenceFieldSpec{key: string(key), label: m.tr(string(key))}
	switch key {
	case preferences.SubscriptionUserAgent:
		spec.rule = m.tr("settings.app.userAgent.limit", preferences.MaxDefaultUserAgentBytes)
		spec.help = m.tr(string(key) + ".hint")
	case preferences.SubscriptionTimeout:
		spec.rule = m.tr("settings.app.timeoutRange", preferences.MaxSubscriptionSeconds, preferences.DefaultSubscriptionSeconds)
	case preferences.ManualDelayEndpoint:
		spec.rule = "HTTP(S)"
		spec.help = m.tr(string(key) + ".hint")
	case preferences.ManualDelayTimeout:
		spec.rule = m.tr("settings.app.timeoutRange", preferences.MaxManualDelaySeconds, preferences.DefaultManualDelaySeconds)
	}
	return spec
}

func (m *Model) preferenceFields(width int) []modalTextField {
	if m.form == "editor-preference" {
		title := lipgloss.NewStyle().Bold(true).Render(m.tr("settings.editorCommand"))
		return []modalTextField{m.newModalTextField(formInputID, &m.input, title, m.tr("settings.editorBlank"), m.tr("settings.editorHint"), width)}
	}
	d := &m.clientSetting
	fields := make([]modalTextField, 0, len(d.keys))
	for i, key := range d.keys {
		spec := m.clientPreferenceFieldSpec(key)
		fields = append(fields, m.newModalTextField(string(key), &d.inputs[i], spec.label, spec.rule, spec.help, width))
	}
	return fields
}

func (m *Model) renderPreferenceForm(base string) (string, []layout.Region) {
	width, available := min(60, m.width), m.modalHeight()
	editor := m.form == "editor-preference"
	if width < 24 || available < 6 || !editor && available < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	if !editor && m.clientSetting.id == settingspage.AdvancedID {
		return m.renderAdvancedPreferenceForm(base)
	}
	inner := width - 2*components.DialogPadding
	fields := m.preferenceFields(inner)
	footer := m.textFormFooter(inner)
	form := modalTextForm{fields: fields, footer: footer, message: m.failure, messageColor: theme.Error}
	if editor {
		form.title, form.invalid = fields[0].label, formInputID
		fields[0].label = layout.Block{}
	} else {
		form.title = modalFormTitle(m.tr(m.clientSetting.id), inner)
		form.invalid = m.clientSetting.invalid
	}
	return m.renderTextForm(base, width, form)
}

func (m *Model) renderAdvancedPreferenceForm(base string) (string, []layout.Region) {
	width, available := min(80, m.width), m.modalHeight()
	if width < 36 || available < 13 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*components.DialogPadding
	framed := width >= 56 && available >= 20
	specs := make([]clientPreferenceFieldSpec, 0, len(m.clientSetting.keys))
	labelMin := 1
	for _, key := range m.clientSetting.keys {
		spec := m.clientPreferenceFieldSpec(key)
		specs = append(specs, spec)
		labelMin = max(labelMin, lipgloss.Width(spec.label)+m.icons().SlotWidth(components.TooltipIcon)+2)
	}
	inputWidth := min(36, max(12, inner-labelMin-1))
	labelWidth := inner - inputWidth - 1
	if labelWidth < labelMin {
		return m.renderModalNotice(m.resizeDialogMessage())
	}

	var body layout.Block
	for i, spec := range specs {
		if i == 0 || i == 2 {
			if i > 0 && !framed {
				body.Blank()
			}
			group := settingspage.SubscriptionsID
			if i == 2 {
				group = settingspage.DelayID
			}
			body.Lines = append(body.Lines, theme.Render(m.tr(group), theme.Accent, modalBackground, false))
		}
		label := layout.Block{Lines: []string{spec.label}}
		if spec.help != "" {
			label = m.icons().TooltipLabel(layout.Tooltip{Owner: string(spec.key), Text: spec.help}, spec.label, modalBackground, labelWidth, m.hover, false, true)
		}
		for i := range label.Lines {
			label.Lines[i] = layout.Pad(label.Lines[i], labelWidth)
		}
		if framed {
			for i := range label.Targets {
				label.Targets[i].Y++
			}
			label.Lines = []string{"", label.Lines[0], ""}
		}
		var input layout.Block
		if framed {
			input = m.textFormFieldFramed(string(spec.key), &m.clientSetting.inputs[i], inputWidth, m.clientSetting.invalid == string(spec.key))
		} else {
			input = m.textFormFieldRounded(string(spec.key), &m.clientSetting.inputs[i], inputWidth, m.clientSetting.invalid == string(spec.key))
		}
		field := components.Join(1, label, input)
		if framed && i%2 == 1 {
			previous := specs[i-1]
			body.Lines[len(body.Lines)-1] = m.advancedPreferenceSeparator(labelWidth, inputWidth, previous.key, m.clientSetting.invalid == previous.key)
			for j := range field.Targets {
				field.Targets[j].Y--
			}
			field.Lines = field.Lines[1:]
		}
		body.Append(field)
	}
	if m.failure != "" {
		body.Blank()
		body.Lines = append(body.Lines, modalFeedback(m.failure, theme.Error, inner, available)...)
	}

	footer := m.textFormFooter(inner)
	bodyY := 3
	footerY := bodyY + len(body.Lines) + 1
	height := footerY + len(footer.Lines) + 1
	if height > available {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	hits := surface.PutBlock(components.DialogPadding, 1, modalFormTitle(m.tr(settingspage.AdvancedID), inner))
	surface.Divider(2)
	hits = append(hits, surface.PutBlock(components.DialogPadding, bodyY, body)...)
	surface.Divider(footerY - 1)
	hits = append(hits, surface.PutBlock(components.DialogPadding, footerY, footer)...)
	return surface.Render(base), hits
}

func (m *Model) advancedPreferenceSeparator(labelWidth, inputWidth int, id string, invalid bool) string {
	edge := components.InputBorder(m.inputFocus == id || m.inputFocus == id+".clear", m.hover == id, invalid)
	return strings.Repeat(" ", labelWidth+1) + theme.Render("├"+strings.Repeat("─", inputWidth-2)+"┤", edge, modalBackground, false)
}
