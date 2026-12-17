package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) renderWebsiteEditor(base string) (string, []layout.Region) {
	if m.width < 24 || m.modalHeight() < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	width := min(60, m.width)
	inner := width - 2*components.DialogPadding
	e := &m.websiteEditor
	title := m.tr("websiteEditor.add")
	if e.original.URL != "" {
		title = m.tr("websiteEditor.edit")
	}
	form := modalTextForm{
		title: modalFormTitle(title, inner),
		fields: []modalTextField{
			m.newModalTextField("websiteEditor.address", &e.address, m.tr("websiteEditor.address"), m.tr("websiteEditor.format"), m.tr("websiteEditor.addressHelp"), inner),
			m.newModalTextField("websiteEditor.name", &e.name, m.tr("websiteEditor.name"), m.tr("websiteEditor.hostname"), "", inner),
		},
		footer: m.profileFooter(inner,
			profilepage.Button{ID: "websiteEditor.cancel", Label: m.tr("websiteEditor.cancel")},
			profilepage.Button{ID: "websiteEditor.save", Label: m.tr("websiteEditor.save"), Primary: true},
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
