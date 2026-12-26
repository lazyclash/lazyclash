package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const terminalForm = "terminal-prompt"

type terminalPrompt struct {
	focus     string
	command   string
	revision  uint64
	temporary bool
}

func (p terminalPrompt) activation() bool { return p.temporary || p.command != "" }

func (p terminalPrompt) labels() (string, string) {
	if p.activation() {
		return "wizard.cancel", "terminal.useNow"
	}
	return "wizard.cancel", "terminal.startConfirm"
}

func (m *Model) offerTemporaryBash() {
	view := m.navigationOptions().networkView()
	if !m.quitting && m.inputLayer() == layerPage && m.snapshot.TerminalProxy.CanStartBash &&
		m.snapshot.Service.Active && view.TerminalStatus().Toggle.Enabled() {
		m.form, m.terminalPrompt = terminalForm, terminalPrompt{focus: "terminalPrompt.confirm", temporary: true}
	}
}

func (m *Model) offerTerminalActivation() {
	op := m.notification.operation
	command := networkview.ActivationCommand(m.snapshot.TerminalProxy)
	if m.quitting || op.Page != m.page || m.inputLayer() != layerPage {
		return
	}
	if m.snapshot.TerminalProxy.CanStartBash {
		m.offerTemporaryBash()
		return
	}
	if command == "" || !m.snapshot.TerminalProxy.Desired {
		return
	}
	if i := m.notification.Index(op.ID, op.Key); i >= 0 && m.notification.Items[i].Kind == "working" {
		m.dismissNotificationID(m.notification.Items[i].ID)
	}
	m.form, m.terminalPrompt = terminalForm, terminalPrompt{focus: "terminalPrompt.confirm", command: command, revision: m.snapshot.TerminalProxy.Revision}
}

func (m *Model) renderTerminalPrompt(base string) (string, []layout.Region) {
	p := &m.terminalPrompt
	title := m.tr("terminal.startTitle")
	details := []string{m.tr("terminal.startHelp")}
	width := min(m.width, 72)
	if p.temporary {
		title = m.tr("terminal.temporaryTitle")
		details = []string{m.tr("terminal.temporaryHelp")}
	} else if p.command != "" {
		title = m.tr("terminal.activateTitle")
		details = []string{m.tr("terminal.useNowHelp")}
	} else if m.snapshot.TerminalCanOpenBash() {
		details = []string{m.tr("terminal.temporaryStartHelp")}
	}
	cancel, confirm := p.labels()
	b := modal.Confirmation(width, m.modalHeight(), theme.Render(title, theme.Foreground, modalBackground, false), details,
		m.modalButton("terminalPrompt.cancel", m.tr(cancel), widget.ButtonSecondary, p.focus),
		m.modalButton("terminalPrompt.confirm", m.tr(confirm), widget.ButtonPrimary, p.focus))
	if len(b.Targets) == 0 {
		p.focus = "terminalPrompt.cancel"
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	return m.paintConfirmation(base, width, b)
}

func (m *Model) terminalPromptAction(id string) tea.Cmd {
	if m.form != terminalForm || m.busy || m.quitting {
		return nil
	}
	if id != "terminalPrompt.cancel" && (id != "terminalPrompt.confirm" || !m.targetVisible(id)) {
		return nil
	}
	p := m.terminalPrompt
	m.form, m.terminalPrompt = "", terminalPrompt{}
	if p.command != "" {
		status := m.snapshot.TerminalProxy
		if m.snapshotStale || !status.Desired || p.revision != status.Revision || p.command != networkview.ActivationCommand(status) {
			return nil
		}
		if id == "terminalPrompt.cancel" {
			return m.terminalProxyAction(false)
		}
		m.exitResult.SubshellRevision = p.revision
		return m.requestQuit()
	}
	if id == "terminalPrompt.cancel" {
		return nil
	}
	if p.temporary {
		if m.snapshotStale || !m.snapshot.TerminalProxy.CanStartBash || !m.snapshot.Service.Active ||
			!m.navigationOptions().networkView().TerminalStatus().Toggle.Enabled() {
			return nil
		}
		m.exitResult.TemporaryBash = true
		return m.requestQuit()
	}
	if on, ok := m.navigationOptions().networkView().TerminalStatus().Toggle.Intent(); !ok || !on {
		return nil
	}
	return m.startTerminalProxy(nil, 0)
}

func (m *Model) startTerminalProxy(conflict *app.StartPortConflict, port int) tea.Cmd {
	op := notificationOperation{Key: "terminal-proxy", Context: m.tr("terminal.title")}
	if m.snapshot.TerminalProxy.CanStartBash {
		backend := m.backend
		return m.begin(m.tr("terminal.starting"), "", func(ctx context.Context) error {
			if conflict != nil {
				return backend.StartWithPort(ctx, conflict, port)
			}
			return backend.Control(ctx, "start")
		}, op)
	}
	backend, ok := m.backend.(interface {
		terminalProxyBackend
		EnsureTerminalProxy(context.Context) (shellproxy.Status, error)
		StartWithPort(context.Context, *app.StartPortConflict, int) error
	})
	if !ok {
		return nil
	}
	return m.begin(m.tr("terminal.starting"), m.tr("terminal.saved"), func(ctx context.Context) error {
		if conflict != nil {
			if err := backend.StartWithPort(ctx, conflict, port); err != nil {
				return err
			}
			return backend.SetTerminalProxy(ctx, true)
		}
		_, err := backend.EnsureTerminalProxy(ctx)
		return err
	}, op)
}
