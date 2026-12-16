package tui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const installLanguage = "install.language"

func (m *Model) installLanguageAvailable() bool {
	return m.page == "overview" && !m.sidebarOpen && m.inlineInstallVisible() &&
		m.wizard.inline && m.wizard.step == stepVersion && !m.snapshot.Installed && !m.snapshot.HasRun
}

// Use the destination language's own name so the first screen is readable
// even when the terminal locale picked the wrong language.
func (m *Model) alternateLanguage() (i18n.Localizer, string) {
	if m.locale.Language() == i18n.Chinese {
		return i18n.New(i18n.English), i18n.EnglishName
	}
	return i18n.New(i18n.Chinese), i18n.ChineseName
}

func (m *Model) switchInstallLanguage() tea.Cmd {
	other, _ := m.alternateLanguage()
	return m.changeLanguage(other.Language())
}

// Keep the form's wrap points and pointer targets stable when switching
// languages. A row gained or lost here also resizes the landscape above it.
func (m *Model) installLabelWidth(id string) int {
	width := ansi.StringWidth(m.tr(id))
	if m.installLanguageAvailable() {
		other, _ := m.alternateLanguage()
		width = max(width, ansi.StringWidth(other.T(id)))
	}
	return width
}

// Keep L in the same column in both languages. The padding belongs to the
// layout, not the pointer target. Keep the form and sky controls ahead of
// the optional Ctrl+T hint when space is tight.
func (o dashboardOptions) installLanguageTail(width int, compact bool, bindings shortcuts.Hints) (string, layout.Region, bool) {
	// Editors own letter keys. The language name remains clickable.
	var key string
	if !o.EditingInput {
		key = shortcuts.InstallLanguage.Help().Key + " "
	}
	nameWidth := max(ansi.StringWidth(i18n.ChineseName), ansi.StringWidth(i18n.EnglishName))
	tail := key + layout.Pad(o.installLanguageName, nameWidth)
	if !compact && !o.EditingInput {
		tail += " · " + o.Locale.T("dashboard.footer.quit")
	}
	var target layout.Region
	if !o.Busy {
		target = layout.Region{ID: installLanguage, X: width - ansi.StringWidth(tail), W: ansi.StringWidth(key + o.installLanguageName), H: 1}
	}
	if compact {
		return tail, target, true
	}
	var form shortcuts.Hints
	skyWidth := 0
	for _, binding := range bindings {
		switch binding.Help().Key {
		case shortcuts.Activate.Help().Key, shortcuts.Back.Help().Key, shortcuts.Next.Help().Key:
			form = append(form, binding)
		case shortcuts.ToggleSky.Help().Key:
			// Avoid hiding the sky key or moving Ctrl+T between Day and Night.
			skyWidth = ansi.StringWidth(" · "+binding.Help().Key+" ") + max(
				ansi.StringWidth(o.Locale.T("dashboard.setup.day")),
				ansi.StringWidth(o.Locale.T("dashboard.setup.night")))
		}
	}
	hide := o.Locale.T("dashboard.footer.hideHints")
	if o.EditingInput {
		hide = "Esc → " + hide
	}
	room := width - ansi.StringWidth(form.String()+"  "+tail)
	if room >= skyWidth+ansi.StringWidth(hide+" · ") {
		tail = hide + " · " + tail
	}
	// A translated form can need compact spacing before the rest of the
	// dashboard does. In particular, keep Esc visible next to Enter.
	return tail, target, room < 0
}
