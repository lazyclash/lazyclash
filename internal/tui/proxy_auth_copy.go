package tui

import (
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) terminalCopyTarget(action string, p *network.Model) (network.CopyTarget, bool) {
	if !m.snapshot.TerminalAuthRequired || !p.Open ||
		p.Kind != "terminal" || p.Step != "edit" {
		return network.CopyTarget{}, false
	}
	env := m.terminalEnvironment()
	if action != "terminal.copyCredentialHTTP" && (action != "terminal.copyCredentialSOCKS" || env.CanApply()) {
		return network.CopyTarget{}, false
	}
	target := network.CopyTarget{
		Action: action, Page: m.page, Dialog: p.Kind, Source: corestatus.ListSourceOf(&m.snapshot),
		Shell: env.Shell, Format: env.CommandFormat(), Port: env.Port,
	}
	return target, target.Port > 0
}

func (m *Model) currentCopyTarget(target *network.CopyTarget, dialog *network.Model) bool {
	now, ok := m.terminalCopyTarget(target.Action, dialog)
	return ok && now == *target
}

// Only the clipboard command captures the URL. The model and its feedback
// retain no credentials.
type proxyCopyMsg struct {
	terminal   *network.CopyTarget
	id         uint64
	accounts   app.ProxyAuthSettings
	generation string
	write      tea.Cmd
	template   bool
	err        error
}

func (m *Model) proxyCopyAccounts(d *modal.Document) {
	for i, name := range m.network.Access.Auth.Current.Usernames {
		m.modalRows().Choice(d, network.CopyAccountID(i), layout.Clean(name), m.network.Focus, "", " "+m.icons().Slot(widget.IconCopy))
	}
}

func (m *Model) currentPortsDialog(p *network.Model) bool {
	return p != nil && p.Open && p.Kind == "proxy" && p.Step == "edit" && m.page == "settings" &&
		m.snapshotReady && m.savedSettingsCurrent(p.Access.Generation) && p.Current == m.snapshot.RuntimeSettings
}

func (m *Model) copyProxyAddress() tea.Cmd {
	p := &m.network
	if m.busy || m.quitting || !m.currentPortsDialog(p) {
		if p.Open && p.Kind == "proxy" && !m.busy {
			p.Problem = m.tr("diagnostic.settings.editChanged")
		}
		return nil
	}
	p.Focus, p.Reveal, p.Problem = network.CopyAddressID, true, ""
	saved := p.Current
	if saved.ProxyAddress("") == "" {
		return nil
	}
	if saved.ProxyUserCount == 0 {
		address := saved.ProxyAddress("")
		m.resolveNotificationIssue(network.CopyAddressID)
		return m.notifyCopyRequest(proxyAddressClipboard(address, m.locale))
	}
	return m.requestProxyCopy(nil, "", nil)
}

func proxyAddressClipboard(address string, locale i18n.Localizer) (tea.Cmd, bool) {
	return tea.SetClipboard(locale.ProxyAddress(address)), strings.Contains(address, "<LAN ")
}

func (m *Model) discardStaleProxyCopy() bool {
	p := &m.network
	// A late response must never reopen a dialog or select an account
	// for a different generation.
	if m.job == network.CopyAddressID && (!p.Open || p.Kind != "terminal" && !m.currentPortsDialog(p)) {
		m.abortLookup()
		p.Cancelling = false
		return true
	}
	if p.Open && p.Kind == "copyProxy" && p.CopyTarget == nil && !m.currentPortsDialog(p.Parent) {
		m.closeNetwork()
		return true
	}
	return false
}

func (m *Model) chooseProxyCopyAccount(id string) tea.Cmd {
	if m.discardStaleProxyCopy() {
		return nil
	}
	index, err := strconv.Atoi(strings.TrimPrefix(id, network.CopyAccountPrefix))
	accounts := m.network.Access.Auth.Current
	if err != nil || index < 0 || index >= len(accounts.Usernames) {
		return nil
	}
	terminal := m.network.CopyTarget
	m.closeNetwork()
	if terminal != nil && !m.currentCopyTarget(terminal, &m.network) {
		return nil
	}
	return m.requestProxyCopy(&accounts, accounts.Usernames[index], terminal)
}

func (m *Model) requestProxyCopy(selected *app.ProxyAuthSettings, name string, terminal *network.CopyTarget) tea.Cmd {
	ctx := m.newJob(network.CopyAddressID, notificationOperation{Key: network.CopyAddressID, Context: m.tr("access.copyAddress")})
	id, backend, locale, generation := m.id, m.backend, m.locale, m.snapshot.Generation
	return func() tea.Msg {
		reply := proxyCopyMsg{id: id, terminal: terminal, generation: generation}
		copyError := func(err error) proxyCopyMsg {
			if terminal != nil {
				// Backend errors can quote a URL. The clipboard is the only
				// destination for credentials in the terminal workflow.
				err = errors.New(locale.T("network.manualConfig.credentialFailed"))
			}
			reply.err = err
			return reply
		}
		accounts, username := selected, name
		if accounts == nil {
			saved, err := backend.GetProxyAuth(ctx)
			if err != nil {
				return copyError(err)
			}
			if len(saved.Usernames) != 1 {
				reply.accounts = saved
				return reply
			}
			accounts, username = &saved, saved.Usernames[0]
		}
		if ctx.Err() != nil {
			return reply
		}
		if terminal != nil {
			address, err := backend.GetTerminalProxyAddress(ctx, *accounts, username, terminal.Port)
			if err != nil {
				return copyError(err)
			}
			if terminal.Action == "terminal.copyCredentialSOCKS" {
				address = "socks5h://" + strings.TrimPrefix(address, "http://")
			}
			reply.write = tea.SetClipboard(address)
			return reply
		}
		address, err := backend.GetProxyAddress(ctx, *accounts, username)
		if err != nil {
			reply.err = err
			return reply
		}
		reply.write, reply.template = proxyAddressClipboard(address, locale)
		return reply
	}
}

func (m *Model) acceptProxyCopy(msg proxyCopyMsg) tea.Cmd {
	if msg.id != m.id || m.job != network.CopyAddressID {
		return nil
	}
	cancelled := m.opCtx.Err() != nil
	m.abortLookup()
	if m.quitting {
		return tea.Quit
	}
	m.network.Cancelling = false
	if msg.terminal != nil {
		if !m.currentCopyTarget(msg.terminal, &m.network) {
			return nil
		}
	} else if !m.currentPortsDialog(&m.network) || !m.savedSettingsCurrent(msg.generation) {
		return nil
	}
	if cancelled {
		return nil
	}
	if msg.err != nil || msg.write == nil && len(msg.accounts.Usernames) == 0 {
		message := m.tr("access.authEmpty")
		if msg.err != nil {
			message = m.localizeError(msg.err)
		}
		m.network.Problem = message
		return nil
	}
	if msg.write != nil {
		if msg.terminal == nil {
			m.resolveNotificationIssue(network.CopyAddressID)
		}
		return m.notifyCopyRequest(msg.write, msg.template)
	}
	p := network.New()
	p.Kind, p.Open, p.Step = "copyProxy", true, "choose"
	p.Focus, p.Reveal = network.CopyAccountID(0), true
	p.Access.Auth.Current, p.Access.Generation = msg.accounts, msg.generation
	// Suspend either editor, including the unsaved draft and scroll position.
	parent := m.network
	if msg.terminal != nil {
		parent.Focus = msg.terminal.Action
	}
	parent.Reveal = true
	p.Parent, p.CopyTarget = &parent, msg.terminal
	m.network = p
	return nil
}
