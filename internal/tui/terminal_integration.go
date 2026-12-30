package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Startup-file changes are independent of Save. Never discard a preference
// draft or let a delayed click act on an unavailable observation.
func (m *Model) canManageIntegration() bool {
	p := &m.network
	return p.Open && p.Kind == "terminal" && p.Step == "edit" && !p.Terminal.Changed() &&
		m.snapshotReady && !m.snapshotStale && m.snapshot.Installed && !m.busy && !m.quitting &&
		m.exitResult.RemovalSession == ""
}

func (m *Model) terminalIntegrationAction(action shellproxy.IntegrationAction) tea.Cmd {
	status := m.snapshot.TerminalProxy
	if !m.canManageIntegration() || !status.CanManage(action) {
		return nil
	}
	if action == shellproxy.RemoveIntegration {
		p := &m.network
		p.Terminal.Removal = network.RemovalTarget(status)
		p.Step, p.Focus, p.Problem, m.hover = "remove", "terminalRemoval.cancel", "", ""
		return nil
	}
	return m.changeTerminalIntegration(status.Shell, action)
}

func (m *Model) renderTerminalRemoval(base string) (string, []layout.Region) {
	p := &m.network
	width := min(m.width, 66)
	target := p.Terminal.Removal
	title := m.tr("terminal.integration.removeTitle", network.ShellName(target.Shell))
	details := []string{m.tr("terminal.integration.removeHelp"), m.tr("terminal.integration.preserved")}
	if target.Loaded || target.Integration == "removing" {
		details = append(details, m.tr("terminal.integration.detachHelp"))
	} else if target.Pending {
		details = append(details, m.tr("terminal.integration.cancelPending"))
	}
	button := func(id, label string, kind widget.ButtonKind) widget.ButtonSpec {
		return widget.ModalFooterButton(id, m.tr(label), widget.ButtonOptions{
			Decorations: m.decorations, Kind: kind, Plain: m.lowColor(),
			Focused: p.PointerFocus.Keyboard(p.Focus) == id, Hovered: m.hover == id,
		})
	}
	b := modal.Confirmation(width, m.modalHeight(), theme.Render(title, theme.Foreground, modalBackground, false), details,
		button("terminalRemoval.cancel", "ports.cancel", widget.ButtonSecondary),
		button("terminalRemoval.confirm", "dashboard.network.removeIntegration", widget.ButtonDangerConfirm))
	if len(b.Targets) == 0 {
		p.Focus = "terminalRemoval.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

func (m *Model) terminalRemovalAction(id string) tea.Cmd {
	p := &m.network
	if p.Step != "remove" || p.Kind != "terminal" || !p.Open || m.busy || m.quitting ||
		id != "terminalRemoval.cancel" && (id != "terminalRemoval.confirm" || !m.targetVisible(id)) {
		return nil
	}
	target := p.Terminal.Removal
	p.Terminal.Removal = network.TerminalRemoval{}
	p.Step, p.Focus, p.Reveal, m.hover = "edit", network.IntegrationID(shellproxy.RemoveIntegration), true, ""
	if id == "terminalRemoval.cancel" {
		return nil
	}
	status := m.snapshot.TerminalProxy
	if !m.canManageIntegration() || network.RemovalTarget(status) != target || !status.CanManage(shellproxy.RemoveIntegration) {
		p.Problem = m.tr("diagnostic.shell.integrationChanged")
		return nil
	}
	return m.changeTerminalIntegration(target.Shell, shellproxy.RemoveIntegration)
}

func (m *Model) changeTerminalIntegration(shell string, action shellproxy.IntegrationAction) tea.Cmd {
	ctx := m.newJob("terminal-integration")
	id, backend := m.id, m.backend
	m.network.Terminal.IntegrationNotice = ""
	m.network.BeginApply()
	m.message = m.tr(network.IntegrationLabel(action))
	return tea.Batch(func() tea.Msg {
		result, err := backend.ManageTerminalIntegration(ctx, shell, action)
		return networkMsg{id: id, kind: "terminal-integration", integrationAction: action, integration: result, err: err}
	}, m.spinner.Tick)
}

func (m *Model) acceptTerminalIntegration(msg networkMsg) {
	p := &m.network
	p.Step = "edit"
	if msg.integration.Status.State != "" {
		m.snapshot.TerminalProxy = msg.integration.Status
	}
	if msg.integration.RemovalSession != "" {
		m.exitResult.RemovalSession = msg.integration.RemovalSession
	}
	p.Focus = m.terminalInitialFocus()
	if msg.err != nil {
		return
	}
	switch msg.integrationAction {
	case shellproxy.InstallIntegration:
		p.Terminal.IntegrationNotice = "terminal.integration.installedHelp"
	case shellproxy.UpdateIntegration:
		p.Terminal.IntegrationNotice = "terminal.integrationUpdated"
	case shellproxy.RepairIntegration:
		p.Terminal.IntegrationNotice = "terminal.integration.repairedHelp"
	case shellproxy.RemoveIntegration:
		if msg.integration.RemovalSession == "" {
			p.Terminal.IntegrationNotice = "terminal.integration.removedHelp"
		}
	}
}
