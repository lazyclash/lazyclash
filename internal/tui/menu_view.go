package tui

import "github.com/nelvko/lazyclash/internal/preferences"

func (m *Model) renderMenu(base string, contentBottom int) string {
	m.menu.Icons = m.icons()
	return m.menu.View(base, m.width, m.height, contentBottom, m.monochrome() || m.effectiveTheme() == preferences.ThemeLight)
}
