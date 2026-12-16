package tui

func (m *Model) openOverviewSettings(section, target string) {
	m.browsePage("settings")
	m.settings.Shortcut = section
	m.settings.PointerFocus = false
	m.focus = target

	m.revealSettingsFocus()
}

func (m *Model) revealSettingsFocus() {
	for _, link := range m.settingsSectionLinks() {
		if link.Focused.ID == "" {
			continue
		}
		m.revealSettingsLink(link)
		return
	}
}
