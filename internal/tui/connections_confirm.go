package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) connectionConfirmationKey(k tea.KeyPressMsg) tea.Cmd {
	if k.IsRepeat {
		return nil
	}
	switch k.String() {
	case "esc", "n":
		return m.connectionActivate("conn.cancel")
	case "y":
		return m.connectionActivate("conn.confirm")
	case "tab", "shift+tab":
		m.focus = nextConfirmationFocus(m.focus, "conn.cancel", "conn.confirm", m.targetVisible("conn.confirm"))
	case "enter", "space", " ":
		if m.focus == "conn.cancel" || m.focus == "conn.confirm" {
			return m.connectionActivate(m.focus)
		}
	}
	return nil
}

func (m *Model) renderConnectionsCloseAll(base string) (string, []layout.Region) {
	width := min(64, max(1, m.width-2))
	focus := m.focus
	if focus != "conn.confirm" {
		focus = "conn.cancel"
	}
	cancel := m.modalButton("conn.cancel", m.tr("connections.cancel"), components.ButtonSecondary, focus)
	confirm := m.modalButton("conn.confirm", m.tr("connections.close_all"), components.ButtonDangerConfirm, focus)
	cancel.Options.Compact, confirm.Options.Compact = true, true
	b := m.confirmationBlock(width, m.tr("connections.confirm_all_title"), []string{m.tr("connections.confirm_all_hint")}, cancel, confirm)
	if len(b.Targets) == 0 {
		// A hidden confirmation cannot retain Enter, even after resizing back.
		if m.focus == "conn.confirm" {
			m.focus = ""
		}
		surface := m.newModalSurface(width, 1)
		surface.Put(0, 0, layout.Crop(m.resizeDialogMessage(), width))
		return surface.Render(base), nil
	}
	m.focus = focus
	return m.paintConfirmation(base, width, b)
}
