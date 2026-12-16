package tui

import (
	"charm.land/lipgloss/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) preferenceFields(width int) []modalTextField {
	if m.form == "editor-preference" {
		title := lipgloss.NewStyle().Bold(true).Render(m.tr("settings.editorCommand"))
		return []modalTextField{m.newModalTextField(formInputID, &m.input, title, m.tr("settings.editorBlank"), m.tr("settings.editorHint"), width)}
	}
	d := &m.clientSetting
	rule := "HTTP(S)"
	limit, fallback := preferences.MaxManualDelaySeconds, preferences.DefaultManualDelaySeconds
	if d.keys[0] == preferences.SubscriptionUserAgent {
		rule = m.tr("settings.app.userAgent.limit", preferences.MaxDefaultUserAgentBytes)
		limit, fallback = preferences.MaxSubscriptionSeconds, preferences.DefaultSubscriptionSeconds
	}
	first, second := string(d.keys[0]), string(d.keys[1])
	return []modalTextField{
		m.newModalTextField(first, &d.inputs[0], m.tr(first), rule, m.tr(first+".hint"), width),
		m.newModalTextField(second, &d.inputs[1], m.tr(second), m.tr("settings.app.timeoutRange", limit, fallback), "", width),
	}
}

func (m *Model) renderPreferenceForm(base string) (string, []layout.Region) {
	width, available := min(60, m.width), m.modalHeight()
	editor := m.form == "editor-preference"
	if width < 24 || available < 6 || !editor && available < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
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
