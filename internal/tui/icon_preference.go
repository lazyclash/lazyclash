package tui

import (
	"cmp"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const iconPreviewForm = "icon-preview"

func (m *Model) currentIconStyle() string {
	return cmp.Or(m.iconOverride, m.iconStyle, preferences.IconsBasic)
}

func (m *Model) icons() components.Icons {
	return components.Icons(m.currentIconStyle() == preferences.IconsNerd)
}

func (m *Model) chooseIconStyle(style string) tea.Cmd {
	if !m.pageSelectionMenuAvailable("settings") || !preferences.ValidIconStyle(style) {
		return nil
	}
	if style == preferences.IconsNerd {
		// Only the preview uses Nerd Fonts until the user confirms.
		m.form, m.iconPreviewFocus = iconPreviewForm, "icons.cancel"
		m.input.Blur()
		return nil
	}
	return m.saveIconStyle(style)
}

func (m *Model) renderIconPreview(base string) (string, []layout.Region) {
	width := min(60, m.width)
	inner := width - 2*components.DialogPadding
	icons := components.NerdIcons
	sample := func(glyph, key string) string {
		return theme.Render(glyph, theme.Accent, modalBackground, false) + icons.LeadingGap() + m.tr(key)
	}
	pair := func(a, b string) string { return layout.Pad(a, inner/2) + b }
	details := []string{
		pair(sample(icons.Page("overview", false), "dashboard.page.overview"), sample(icons.Page("settings", true), "dashboard.page.settings")),
		pair(sample(icons.Glyph(components.IconTest), "tooltip.testLatency"), sample(icons.Glyph(components.IconLocate), "settings.iconStyle.locate")),
		pair(sample(icons.Glyph(components.IconRefresh), "header.refresh"), sample(icons.Glyph(components.IconConfig), "settings.iconStyle.config")),
		pair(sample(icons.Glyph(components.IconCopy), "tooltip.copy"), sample(icons.Glyph(components.IconPaste), "yaml_editor.paste")),
		pair(sample(icons.Glyph(components.IconPause), "connections.pause"), sample(icons.Glyph(components.IconResume), "connections.resume")),
		"", theme.Render(m.tr("settings.iconStyle.hint"), theme.Muted, modalBackground, false),
	}
	cancel := m.modalButton("icons.cancel", m.tr("wizard.cancel"), components.ButtonSecondary, m.iconPreviewFocus)
	confirm := m.modalButton("icons.confirm", m.tr("settings.iconStyle.confirm"), components.ButtonModalAccent, m.iconPreviewFocus)
	cancel.Options.Compact, confirm.Options.Compact = true, true
	b := m.confirmationBlock(width, m.tr("settings.iconStyle.preview"), details, cancel, confirm)
	if len(b.Targets) == 0 || inner < 32 {
		m.iconPreviewFocus = "icons.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

func (m *Model) iconPreviewAction(id string) tea.Cmd {
	if m.form != iconPreviewForm || m.quitting {
		return nil
	}
	switch id {
	case "icons.cancel":
		m.form, m.iconPreviewFocus = "", ""
	case "icons.confirm":
		if !m.busy && m.targetVisible(id) {
			m.form, m.iconPreviewFocus = "", ""
			return m.saveIconStyle(preferences.IconsNerd)
		}
	}
	return nil
}

type iconStyleSavedMsg struct {
	id    uint64
	style string
	err   error
}

func (m *Model) saveIconStyle(style string) tea.Cmd {
	if style == m.iconStyle && m.iconOverride == "" {
		return nil
	}
	ctx := m.newJob("icon-style", notificationOperation{Key: "settings.iconStyle", Context: m.tr("settings.iconStyle")})
	id, backend := m.id, m.backend
	m.message = m.tr("settings.iconStyle.saving")
	return tea.Batch(func() tea.Msg {
		return iconStyleSavedMsg{id, style, backend.SaveIconStylePreference(ctx, style)}
	}, m.spinner.Tick)
}

func (v iconStyleSavedMsg) preferenceJobID() uint64 { return v.id }

func (v iconStyleSavedMsg) applyPreference(m *Model) tea.Cmd {
	if v.err != nil {
		m.failure, m.message = m.localizeError(v.err), ""
		return nil
	}
	m.iconStyle, m.iconOverride = v.style, ""
	m.message = m.tr("settings.iconStyle.saved")
	return nil
}
