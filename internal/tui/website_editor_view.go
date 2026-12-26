package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) renderWebsiteEditor(base string) (string, []layout.Region) {
	if m.width < 24 || m.modalHeight() < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	width := min(68, m.width)
	inner := width - 2*widget.DialogPadding
	e := &m.websiteEditor
	title := m.tr("websiteEditor.add")
	if e.original.URL != "" {
		title = m.tr("websiteEditor.edit")
	}
	form := modalTextForm{
		title: title,
		fields: []modalTextField{
			{id: "websiteEditor.address", input: &e.address, label: widget.InputLabel{
				Text: m.tr("websiteEditor.address"), Required: true,
				Tooltip: layout.Tooltip{Text: m.tr("websiteEditor.addressHelp")},
			}},
			{id: "websiteEditor.name", input: &e.name, label: widget.InputLabel{
				Text: m.tr("websiteEditor.name"),
			}},
		},
		footer: widget.FooterButtons(inner,
			m.dialogAction("websiteEditor.cancel", m.tr("websiteEditor.cancel"), widget.ButtonSecondary),
			m.dialogAction("websiteEditor.save", m.tr("websiteEditor.save"), widget.ButtonPrimary),
		),
		invalid: e.invalid, message: e.err, messageColor: theme.Error,
	}
	if e.canceled && e.err == "" {
		form.message, form.messageColor = m.tr("websiteEditor.notSaved"), theme.Muted
	}
	if m.busy {
		form.message, form.messageColor = m.tr("websiteEditor.saving"), theme.Muted
		if m.opCtx.Err() != nil {
			form.message = m.tr("model.canceling")
		}
	}
	view, hits := m.renderTextForm(base, width, form)
	if m.busy {
		hits = nil
	}
	return view, hits
}
