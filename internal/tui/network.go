package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) openNetwork(kind string) tea.Cmd {
	if kind == "system" && !m.navigationOptions().networkView().CanOpenSettings() {
		return nil
	}
	if !m.snapshot.Installed && kind != "system" {
		m.failure = m.tr("ports.require_install")
		return nil
	}
	p := network.New()
	p.Kind, p.Open, p.ReturnFocus, p.Reveal = kind, true, m.focus, true
	switch kind {
	case "terminal":
		p.Terminal = network.TerminalDraft{
			OriginalDefault: m.snapshot.TerminalDefault, DefaultEnabled: m.snapshot.TerminalDefault,
		}
		p.Step = "edit"
		m.network = p
		m.network.Focus = m.terminalInitialFocus()
		return nil
	case "bypass":
		p.InitBypass(m.snapshot.BypassRules)
		m.network = p
		return nil
	case "system":
		p.Step, p.Focus = "edit", "ports.cancel"
		m.network = p
		return nil
	case "tun":
		p.Step, p.Focus = "edit", "ports.cancel"
		m.network = p
		if _, ok := m.backend.(tunSettingsBackend); ok && m.canConfigureTUN() {
			return m.loadNetwork()
		}
		return nil
	}
	m.network = p
	return m.loadNetwork()
}

func (m *Model) acceptNetwork(msg networkMsg) tea.Cmd {
	if msg.id != m.id || !m.network.Open || msg.kind == "prepare" && m.network.Step != "preparing" {
		return nil
	}
	if msg.kind == "listener-check" {
		if m.network.Step != "applying" {
			return nil
		}
		// The direct save stopped before committing. Handle its validation
		// error or review exactly as a separately prepared plan.
		msg.kind = "prepare"
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy, m.job = false, ""
	m.message = ""
	p := &m.network
	if (p.Cancelling || m.quitting) && (msg.kind == "load" || msg.kind == "prepare" || msg.kind == "core-review") {
		m.closeNetwork()
		return nil
	}
	p.Cancelling, p.Reveal = false, true
	m.reconcileSave(msg.saveOutcome)
	if msg.kind == "bypass" || msg.kind == "bypass-refresh" {
		m.acceptBypass(msg)
		return nil
	}
	p.Problem = ""
	if msg.err != nil {
		p.Problem = m.localizeError(msg.err)
	}
	switch msg.kind {
	case "terminal-default":
		if msg.err != nil {
			p.Step, p.Focus = "edit", "terminal.default"
			return nil
		}
		m.snapshot.TerminalDefault = msg.terminalDefault
		m.closeNetwork()
		m.message = m.tr("network.terminalConfig.saved")
	case "core-review":
		p.Core.Confirmation = msg.coreReview
		p.Review([]string{"ports.restart_warning"})
	case "load":
		if (p.Kind == "auth" || p.Kind == "control") && (!m.snapshot.Installed || msg.generation != m.snapshot.Generation || m.quitting || msg.err == nil && p.Step != "loading") {
			p.Step, p.Focus, p.Problem = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
			return nil
		}
		p.Step, p.Focus = "edit", p.FirstField()
		if msg.err == nil && p.Kind == "tun" {
			if msg.tun.Generation != m.snapshot.Generation {
				p.Step, p.Focus, p.Problem = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
				return nil
			}
			p.InitTUN(msg.tun)
		} else if msg.err == nil && p.Kind == "auth" {
			m.network.InitAuth(msg.auth, msg.passwords)
			p.Access.Generation = msg.generation
		} else if msg.err == nil {
			p.Current = msg.settings
			if p.EditingAccess() {
				m.networkEditor().LoadAccess(msg.generation, msg.secret, msg.addresses)
			}
		} else {
			p.Step, p.Focus = "load-error", "ports.retry"
		}
		for _, area := range p.Access.Areas {
			if area.Err != nil {
				p.Step, p.Focus, p.Problem = "load-error", "ports.retry", m.tr("access.listTooLong")
			}
		}
	case "prepare":
		if p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale) {
			return nil
		}
		if msg.err != nil {
			p.ResumeEditing()
			m.network.RevealControlError(msg.err)
			if m.networkEditor().RevealProxyBindError(msg.err) {
				m.message = ""
			}
			return nil
		}
		switch p.Prepared(msg.plan) {
		case network.CloseEditor:
			m.closeNetwork()
		case network.ApplyPlan:
			return m.applyNetwork()
		}
	case "apply":
		p.RecordApply(msg.result, msg.committed)
		if p.Applied {
			m.message = m.tr("ports.applied")
		} else {
			m.message = m.tr("ports.finished")
		}
		if msg.refreshError != nil {
			p.RefreshError = m.tr("ports.refresh_failed") + " " + m.localizeError(msg.refreshError)
		}
		m.notification.operation.Context = m.tr("notification.ports")
		if p.Core != nil {
			m.notification.operation.Context = m.tr(p.Kind)
			if p.Applied {
				m.message = m.tr("settings.coreSaved", m.tr(p.Kind))
			}
		}
		switch p.Kind {
		case "auth":
			m.notification.operation.Context = m.tr("settings.proxyAuth")
		case "lan", "rules":
			m.notification.operation.Context = m.tr("access." + p.Kind + "Title")
		}
		m.notification.critical = diag.RequiresAttention(msg.err) || msg.refreshError != nil || msg.committed && msg.err != nil
		if (m.notification.critical || m.notification.retainDialog) && (msg.err != nil || msg.refreshError != nil) {
			var summary []string
			if p.Applied {
				summary = append(summary, m.message)
			}
			if msg.err != nil {
				reason := p.Problem
				if p.Applied {
					reason = m.tr("ports.endpoint_failed")
				}
				summary = append(summary, reason)
			}
			if msg.refreshError != nil {
				summary = append(summary, m.tr("notification.state_unknown"))
			}
			m.failure = strings.Join(summary, " · ")
			m.notification.details = m.locale.Error(errors.Join(msg.err, msg.refreshError))
		}
		switch {
		case msg.err == nil && msg.refreshError == nil:
			m.closeNetwork()
		case !p.Applied && !m.notification.critical:
			p.ResumeEditing()
			m.message = ""
			m.network.RevealControlError(msg.err)
			if m.networkEditor().RevealProxyBindError(msg.err) {
				m.message = ""
			}
		}
	}
	return nil
}

func (m *Model) closeNetwork() {
	if m.busy {
		m.cancelTask(false)
		return
	}
	if parent := m.network.Parent; parent != nil {
		// A child saves only its own fields. Rebase the LAN form on this
		// verified commit without losing the pending switch or bind address.
		if parent.Kind == "lan" && m.network.Applied {
			saved := m.network.Result.Settings
			parent.Current.AccessRules = saved.AccessRules
			parent.Current.ProxyUserCount = saved.ProxyUserCount
			if parent.Current == m.snapshot.RuntimeSettings && !m.snapshotStale {
				parent.Access.Generation = m.snapshot.Generation
			}
		}
		m.hover = ""
		m.network = *parent
		return
	}
	m.network.DiscardDraft()
	if m.network.Kind == network.GeoScheduleID && m.form == geoForm && m.geo != nil {
		m.geo.focus, m.hover = "geo.schedule", ""
		return
	}
	m.focus = m.network.ReturnFocus
	if m.network.Kind == "system" || m.network.Kind == "tun" || m.page == "overview" && m.network.Kind == "terminal" {
		m.syncNetworkActionFocus()
	} else if !m.snapshot.Installed {
		m.focus = "install"
	}
	if m.network.Step == "loading" || m.network.Step == "preparing" {
		m.message = ""
	}
	if m.page == "settings" || m.page == "overview" {
		// A saved value can wrap onto a new line at the viewport edge.
		m.revealContentFocus()
	}
}

func (m *Model) dnsProbeSource() app.ConfigSource {
	if !m.snapshotReady || !m.snapshot.Installed || m.listsStale() || m.snapshotReadError != nil {
		return app.ConfigSource{}
	}
	return m.snapshot.DNSProbeSource()
}

func (m *Model) activateNetwork(id string) tea.Cmd {
	p := &m.network
	if !p.AcceptsAction(id) {
		return nil
	}
	// A command can arrive between snapshot adoption and the next layout.
	if (id == "ports.apply" || id == "ports.save" || id == "ports.retry") &&
		p.HasPendingDraft() && p.InvalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale) {
		return nil
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if p.Cancelling && id == "ports.cancel" {
		return nil
	}
	if m.busy {
		if id == "ports.cancel" {
			m.cancelTask(false)
		}
		return nil
	}
	if p.Kind == network.DNSQueryID && id != "ports.cancel" {
		ctx, backend := m.ctx, m.backend
		return m.networkEditor().DNSQueryAction(id, m.dnsProbeSource(), func(name string, source app.ConfigSource) (app.DNSProbeResult, app.DNSProbeResult) {
			return backend.ProbeDNSIPv4(ctx, name, source)
		})
	}
	if strings.HasPrefix(id, "bypass.") {
		return m.bypassAction(id)
	}
	if p.StartConflict != nil {
		return m.startPortAction(id)
	}
	if p.Kind == "copyProxy" && strings.HasPrefix(id, network.CopyAccountPrefix) {
		return m.chooseProxyCopyAccount(id)
	}
	if p.Kind == "tun" && (strings.HasPrefix(id, "tun.") || id == "ports.save" || id == "ports.apply" || id == "ports.back" || id == "ports.cancel" && p.TUN.Editing != "") {
		return m.networkTUNActivate(id)
	}
	if p.Core != nil && p.Step == "edit" {
		if domain, ok := p.DNSQueryDomain(id); ok {
			parent := *p
			*p = network.NewDNSQuery(domain, &parent)
			return nil
		}
		if handled, cmd := m.networkEditor().ActivateCoreField(id); handled {
			if id == network.CoreEnabledID {
				m.animateSwitch(id, p.Core.Enabled)
			}
			return cmd
		}
	}
	if p.EditingAccess() && p.Step == "edit" {
		if p.Kind == "lan" && (id == network.AccessRulesID || id == network.ProxyAuthID) {
			kind := "rules"
			if id == network.ProxyAuthID {
				kind = "auth"
			}
			parent := *p
			parent.Focus, parent.Reveal = id, true
			cmd := m.openNetwork(kind)
			if cmd != nil {
				m.network.Parent = &parent
				m.hover = ""
			}
			return cmd
		}
		if p.Kind == "proxy" {
			if id == network.CopyAddressID {
				return m.copyProxyAddress()
			}
			if handled, cmd := m.networkEditor().PortAction(m.ctx, id, m.animateSwitch); handled {
				return cmd
			}
		}
		if p.CopyCredentialField(id) != "" || id == "ports.copyHTTPControl" || id == "ports.copyHTTPSControl" {
			return m.requestAccessCopy(id)
		}
		if handled, cmd := p.ActivateField(id, m.animateSwitch); handled {
			return cmd
		}
	}
	switch id {
	case "system.enable", "system.disable":
		if p.Open && p.Kind == "system" && id == m.navigationOptions().networkView().DesktopAction() {
			m.closeNetwork()
			return m.systemProxyAction(id == "system.enable")
		}
	case "terminal.updateIntegration":
		return m.updateTerminalIntegration()
	case network.TerminalFormatID:
		if m.canChooseTerminalFormat() && !m.menu.IsOpen() {
			if anchor, ok := layout.Find(m.targets, id); ok {
				m.hover, p.Focus, p.Reveal = "", id, true
				m.terminalEnvironment().FormatSelect(m.icons()).Show(&m.menu, anchor)
			}
		}
	case "terminal.default":
		if p.Open && p.Kind == "terminal" && p.Step == "edit" && m.navigationOptions().networkView().HasAutomaticTerminal() {
			p.Terminal.DefaultEnabled = !p.Terminal.DefaultEnabled
			m.animateSwitch(id, p.Terminal.DefaultEnabled)
		}
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS":
		if target, ok := m.terminalCopyTarget(id, p); ok {
			p.Focus, p.Problem = id, ""
			return m.requestProxyCopy(nil, "", &target)
		}
	case "terminal.copyApply", "terminal.copyClose", "terminal.copyHTTP", "terminal.copySOCKS":
		if p.Kind == "terminal" && p.Step == "edit" {
			if value := m.terminalEnvironment().Clipboard(id); value != "" {
				return m.notifyCopyRequest(tea.SetClipboard(value), false)
			}
		}
	case "terminal.copyActivation":
		if p.Open && p.Kind == "terminal" && p.Step == "edit" {
			if command := networkview.IntegrationCommand(m.snapshot.TerminalProxy); command != "" {
				return m.notifyCopyRequest(tea.SetClipboard(command), false)
			}
		}
	case "ports.cancel", "ports.done":
		m.closeNetwork()
	case "ports.save":
		return m.prepareNetwork()
	case "ports.apply":
		if p.Core != nil {
			return m.saveCoreEditor()
		}
		return m.applyNetwork()
	case "ports.back":
		p.ResumeEditing()
	case "ports.retry":
		if p.Step == "load-error" {
			return m.loadNetwork()
		}
		p.ResumeEditing()
		return m.prepareNetwork()
	}
	return nil
}

func (m *Model) updateNetworkInput(msg tea.Msg) tea.Cmd {
	if m.busy {
		return nil
	}
	return m.network.UpdateInput(msg, m.locale)
}

func (m *Model) networkKey(k tea.KeyPressMsg) tea.Cmd {
	p := &m.network
	key := k.String()
	// Holding Escape across a child dialog must not discard the parent draft.
	if key == "esc" && k.IsRepeat {
		return nil
	}
	if m.busy {
		if key == "esc" {
			m.cancelTask(false)
		}
		return nil
	}
	if p.Kind != "" && key != "esc" && len(p.Controls) == 0 {
		return nil
	}
	if (key == "enter" || key == "space" || key == " ") && !p.EditingText() {
		if k.IsRepeat {
			return nil
		}
		if !m.targetVisible(p.Focus) {
			p.Reveal = true
			return nil
		}
	}
	if p.Kind == network.DNSOverrideID && (key == "shift+f10" || key == "menu") && !k.IsRepeat && p.DNSRuleMenu(p.Focus) {
		return nil
	}
	action, cmd := p.HandleKey(k, m.locale)
	if action != "" {
		return m.activateNetwork(action)
	}
	return cmd
}

func (m *Model) networkMouse(event tea.MouseMsg) tea.Cmd {
	id, activate := m.network.Pointer(event, m.targets)
	m.hover = id
	if m.network.Kind == network.DNSOverrideID && !m.busy {
		if click, ok := event.(tea.MouseClickMsg); ok && click.Button == tea.MouseRight && m.network.DNSRuleMenu(id) {
			return nil
		}
		if activate && m.network.SelectDNSRule(id) {
			return nil
		}
	}
	if !activate {
		return nil
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if !strings.HasPrefix(id, network.BindOptionPrefix) {
		m.network.PointerFocus = widget.PointerFocus(id)
	}
	m.network.Focus = id
	return m.activateNetwork(id)
}

func (m *Model) openCoreEditor(id string) bool {
	if !m.pageSelectionMenuAvailable("settings") || !m.snapshot.Installed || m.snapshotStale {
		return false
	}
	m.network = network.NewCoreEditor(id, m.snapshot, m.locale)
	return true
}
