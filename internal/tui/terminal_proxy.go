package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
)

type terminalProxyBackend interface {
	SetTerminalProxy(context.Context, bool) error
}

func (m *Model) terminalProxyAction(enabled bool) tea.Cmd {
	if enabled && m.snapshot.TerminalCanStart() {
		m.form, m.terminalPrompt = terminalForm, terminalPrompt{focus: "terminalPrompt.cancel"}
		return nil
	}
	if enabled && m.snapshot.TerminalProxy.CanStartBash {
		m.offerTemporaryBash()
		return nil
	}
	backend, ok := m.backend.(terminalProxyBackend)
	if !ok {
		return nil
	}
	return m.begin(m.tr("terminal.updating"), m.tr("terminal.saved"), func(ctx context.Context) error {
		return backend.SetTerminalProxy(ctx, enabled)
	}, notificationOperation{Key: "terminal-proxy", Context: m.tr("terminal.title")})
}

func (m *Model) terminalDefaultLabel(enabled bool) string {
	if enabled {
		return m.tr("dashboard.control.on")
	}
	return m.tr("dashboard.control.off")
}
