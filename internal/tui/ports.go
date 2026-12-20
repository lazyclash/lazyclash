package tui

import (
	"context"
	"errors"
	"strings"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type portsState struct {
	open, cancelling, applied bool
	kind                      string
	startConflict             *app.StartPortConflict
	startTerminal             bool
	saveWarnings              []string
	core                      *coreDraft
	access                    accessDraft
	terminal                  terminalDraft
	bypassOriginal            localproxy.BypassRules
	desktopBypassChanged      bool
	tun                       tunDraft
	step, focus, returnFocus  string
	pointerFocus              components.PointerFocus
	controls                  []string
	mixed                     textinput.Model
	current                   app.RuntimeSettings
	plan                      app.RuntimeSettingsPlan
	result                    app.RuntimeSettingsResult
	parent                    *portsState // Terminal dialog suspended by the proxy-port editor or account picker.
	copyTarget                *terminalCopyTarget
	pendingLANToggle          *bool
	pendingControlToggle      *bool
	err, refreshError         string
	viewport                  viewport.Model
	bodyBounds                layout.Region
	reveal                    bool
}

type portsMsg struct {
	id                 uint64
	kind               string
	coreReview         *app.CoreRestartConfirmation
	settings           app.RuntimeSettings
	addresses          []app.BindAddressOption
	auth               app.ProxyAuthSettings
	passwords          map[string]string
	secret, generation string
	savedBypass        localproxy.BypassRules
	plan               app.RuntimeSettingsPlan
	result             app.RuntimeSettingsResult
	err                error
	saveOutcome
}

func (m *Model) portsSaveLabel() string {
	if m.ports.stagingTerminalPort() {
		return m.tr("network.terminalConfig.confirm")
	}
	return m.tr("profile_settings.save")
}

func (p *portsState) applyLabel() string {
	if p.core != nil || p.plan.RestartRequired {
		return "ports.apply_restart"
	}
	return "ports.apply"
}

func newPortsState() portsState {
	input := textinput.New()
	input.SetVirtualCursor(false)
	input.CharLimit = 16
	components.StyleInput(&input, theme.InputBackground, false)
	view := viewport.New()
	view.SoftWrap = false
	return portsState{mixed: input, focus: "ports.mixed", viewport: view}
}

func (m *Model) openNetworkConfig(kind string) tea.Cmd {
	if kind == "system" && !m.navigationOptions().networkView().CanOpenSettings() {
		return nil
	}
	if !m.snapshot.Installed && kind != "system" {
		m.failure = m.tr("ports.require_install")
		return nil
	}
	p := newPortsState()
	p.kind, p.open, p.returnFocus, p.reveal = kind, true, m.focus, true
	switch kind {
	case "terminal":
		p.terminal = terminalDraft{
			originalDefault: m.snapshot.TerminalDefault, defaultEnabled: m.snapshot.TerminalDefault,
		}
	case "bypass":
		p.initBypass(m.snapshot.BypassRules)
		m.ports = p
		return nil
	case "system":
		p.step, p.focus = "edit", "ports.cancel"
		m.ports = p
		return nil
	case "tun":
		p.step, p.focus = "edit", "ports.cancel"
		p.tun = tunDraft{original: m.snapshot.TUN, enabled: m.snapshot.TUN}
		if m.canConfigureTUN() && m.snapshot.Capabilities.TUNScope == "uid" && m.snapshot.Capabilities.TUNAuthorized && !m.snapshot.TUN {
			p.focus = "tun.revoke"
		}
		m.ports = p
		return nil
	}
	m.ports = p
	return m.loadPorts()
}

func (m *Model) loadPorts() tea.Cmd {
	ctx := m.newJob("ports-load")
	id, backend, kind := m.id, m.backend, m.ports.kind
	generation, snapshotSettings := m.snapshot.Generation, m.snapshot.RuntimeSettings
	m.ports.step, m.ports.err, m.ports.cancelling = "loading", "", false
	m.message = m.tr("ports.loading_message")
	return tea.Batch(func() tea.Msg {
		if kind == "auth" {
			users, passwords, err := backend.GetProxyAuthEditor(ctx, snapshotSettings, generation)
			return portsMsg{id: id, kind: "load", auth: users, passwords: passwords, generation: generation, err: err}
		}
		s, err := backend.GetRuntimeSettings(ctx)
		result := portsMsg{id: id, kind: "load", settings: s, generation: generation, err: err}
		if kind == "control" && err == nil {
			result.secret, result.err = backend.GetControllerSecret(ctx, s, generation)
		}
		if kind == "lan" && err == nil {
			result.addresses = backend.BindAddressOptions(ctx)
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) preparePorts() tea.Cmd {
	p := &m.ports
	if !p.open || p.step != "edit" || m.busy || m.quitting {
		return nil
	}
	if p.core != nil {
		return m.saveCoreEditor()
	}
	backend := m.backend
	if p.kind == "bypass" {
		return m.saveBypass()
	}
	if p.kind == "terminal" {
		if !p.terminal.changed(p.current.MixedPort) {
			return nil
		}
		original, settings := p.current, p.terminalProposal()
		return m.checkPorts(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
			return backend.PrepareRuntimeSettingsEdit(ctx, original, settings)
		})
	}
	if !p.accessEditor() {
		return nil
	}
	if p.kind == "auth" {
		prefixes, err := m.proxyAuthPrefixes()
		if err != nil {
			p.access.sections[proxyAuthBypass] = true
			p.focus, p.reveal = proxyAuthPrefixes, true
			return nil
		}
		if !m.proxyAuthChanged(prefixes) {
			return nil
		}
		users, valid := m.proxyAuthUsers()
		if !valid {
			return nil
		}
		original := p.access.auth.current
		return m.checkPorts(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
			return backend.PrepareProxyAuthRules(ctx, original, users, prefixes)
		})
	}
	settings, valid := m.accessProposal()
	if !valid || settings == p.current {
		return nil
	}
	if p.stageTerminalPort(settings.MixedPort) {
		m.closePorts()
		return nil
	}
	p.normalizeProxyZero()
	original := p.current
	return m.checkPorts(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
		return backend.PrepareRuntimeSettingsEdit(ctx, original, settings)
	})
}

func (m *Model) checkPorts(prepare func(context.Context) (app.RuntimeSettingsPlan, error)) tea.Cmd {
	ctx := m.newJob("ports-prepare")
	id := m.id
	m.ports.beginCheck()
	m.message = m.tr("ports.checking_message")
	return tea.Batch(func() tea.Msg {
		plan, err := prepare(ctx)
		return portsMsg{id: id, kind: "prepare", plan: plan, err: err}
	}, m.spinner.Tick)
}

func (m *Model) applyPorts() tea.Cmd {
	if m.busy || (m.ports.step != "review" && m.ports.step != "preparing") {
		return nil
	}
	ctx := m.newJob("ports-apply")
	m.message = m.tr("ports.applying_message")
	return tea.Batch(m.ports.applyCommand(ctx, m.id, m.backend), m.spinner.Tick)
}

func (m *Model) acceptPorts(msg portsMsg) tea.Cmd {
	if msg.id != m.id || !m.ports.open || msg.kind == "prepare" && m.ports.step != "preparing" {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy, m.job = false, ""
	m.message = ""
	p := &m.ports
	if (p.cancelling || m.quitting) && (msg.kind == "load" || msg.kind == "prepare" || msg.kind == "core-review") {
		m.closePorts()
		return nil
	}
	p.cancelling, p.reveal = false, true
	m.reconcileSave(msg.saveOutcome)
	if msg.kind == "bypass" || msg.kind == "bypass-refresh" {
		m.acceptBypass(msg)
		return nil
	}
	p.err = ""
	if msg.err != nil {
		p.err = layout.Clean(m.localizeError(msg.err))
	}
	switch msg.kind {
	case "core-review":
		p.core.confirmation = msg.coreReview
		p.review([]string{"ports.restart_warning"})
	case "load":
		if (p.kind == "auth" || p.kind == "control") && (!m.snapshot.Installed || msg.generation != m.snapshot.Generation || m.quitting || msg.err == nil && p.step != "loading") {
			p.step, p.focus, p.err = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
			return nil
		}
		p.step, p.focus = "edit", p.firstField()
		if msg.err == nil && p.kind == "auth" {
			m.initProxyAuthDraft(msg.auth, msg.passwords)
			p.access.generation = msg.generation
		} else if msg.err == nil {
			p.current = msg.settings
			if p.kind == "terminal" {
				p.terminal.mixedPort = p.current.MixedPort
				switch {
				case networkview.ActivationCommand(m.snapshot.TerminalProxy) != "":
					p.focus = "terminal.copyActivation"
				case m.canUpdateTerminalIntegration():
					p.focus = "terminal.updateIntegration"
				case !m.navigationOptions().networkView().HasAutomaticTerminal() && m.manualPort() > 0:
					p.focus = m.manualAddressCopyID("HTTP")
				}
			}
			if p.accessEditor() {
				m.initAccessDraft()
				if p.kind == "control" {
					p.access.generation, p.access.savedSecret = msg.generation, msg.secret
					p.access.inputs["ports.secret"].SetValue(msg.secret)
					if p.pendingControlToggle != nil {
						desired := *p.pendingControlToggle
						p.pendingControlToggle = nil
						p.access.controlEnabled = desired
						if desired && strings.TrimSpace(p.field("ports.address").Value()) == "" && strings.TrimSpace(p.field("ports.https").Value()) == "" {
							p.field("ports.address").SetValue("127.0.0.1:9090")
						}
						p.focus = controlEnabledID
					}
				}
			}
			if p.kind == "lan" {
				m.initBindMenu(msg.addresses)
				if p.pendingLANToggle != nil {
					p.access.allowLAN = *p.pendingLANToggle
					p.pendingLANToggle = nil
					p.focus = allowLANID
				}
			}
		} else {
			p.step, p.focus = "load-error", "ports.retry"
		}
		for _, area := range p.access.areas {
			if area.Err != nil {
				p.step, p.focus, p.err = "load-error", "ports.retry", m.tr("access.listTooLong")
			}
		}
	case "prepare":
		if p.invalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale) {
			return nil
		}
		if msg.err != nil {
			p.resumeEditing()
			m.revealControlError(msg.err)
			m.revealProxyBindError(msg.err)
			return nil
		}
		switch p.prepared(msg.plan, m.locale) {
		case closeEditor:
			m.closePorts()
		case applyPlan:
			return m.applyPorts()
		}
	case "apply":
		p.recordApply(msg.result, msg.committed)
		if p.applied {
			m.message = m.tr("ports.applied")
		} else {
			m.message = m.tr("ports.finished")
		}
		if msg.refreshError != nil {
			p.refreshError = m.tr("ports.refresh_failed") + " " + m.localizeError(msg.refreshError)
		}
		m.notification.operation.Context = m.tr("notification.ports")
		if p.core != nil {
			m.notification.operation.Context = m.tr(p.kind)
			if p.applied {
				m.message = m.tr("settings.coreSaved", m.tr(p.kind))
			}
		}
		switch p.kind {
		case "auth":
			m.notification.operation.Context = m.tr("settings.proxyAuth")
		case "lan", "rules":
			m.notification.operation.Context = m.tr("access." + p.kind + "Title")
		}
		m.notification.critical = diagnostic.RequiresAttention(msg.err) || msg.refreshError != nil || msg.committed && msg.err != nil
		if (m.notification.critical || m.notification.retainDialog) && (msg.err != nil || msg.refreshError != nil) {
			var summary []string
			if p.applied {
				summary = append(summary, m.message)
			}
			if msg.err != nil {
				reason := p.err
				if p.applied {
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
			m.closePorts()
		case !p.applied && !m.notification.critical:
			p.resumeEditing()
			m.message = ""
			m.revealControlError(msg.err)
			m.revealProxyBindError(msg.err)
		}
	}
	return nil
}

func (m *Model) closePorts() {
	if m.busy {
		m.cancelTask(false)
		return
	}
	if parent := m.ports.parent; parent != nil {
		m.ports = *parent
		return
	}
	m.ports.discardDraft()
	m.focus = m.ports.returnFocus
	if m.ports.kind == "system" || m.ports.kind == "tun" || m.page == "overview" && m.ports.kind == "terminal" {
		m.syncNetworkActionFocus()
	} else if !m.snapshot.Installed {
		m.focus = "install"
	}
	if m.ports.step == "loading" || m.ports.step == "preparing" {
		m.message = ""
	}
	if m.page == "settings" || m.page == "overview" {
		// A saved value can wrap onto a new line at the viewport edge.
		m.revealContentFocus()
	}
}

func (m *Model) portsActivate(id string) tea.Cmd {
	p := &m.ports
	if !p.acceptsAction(id) {
		return nil
	}
	// A command can arrive between snapshot adoption and the next layout.
	if (id == "ports.apply" || id == "ports.save" || id == "ports.retry") &&
		p.hasPendingDraft() && p.invalidateStaleDraft(m.snapshot.Installed, m.snapshot.Generation, m.locale) {
		return nil
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if p.cancelling && id == "ports.cancel" {
		return nil
	}
	if m.busy {
		if id == "ports.cancel" {
			m.cancelTask(false)
		}
		return nil
	}
	if strings.HasPrefix(id, "bypass.") {
		return m.bypassAction(id)
	}
	if p.startConflict != nil {
		return m.startPortAction(id)
	}
	if p.kind == "copyProxy" && strings.HasPrefix(id, proxyCopyAccountPrefix) {
		return m.chooseProxyCopyAccount(id)
	}
	if p.kind == "tun" && strings.HasPrefix(id, "tun.") {
		return m.networkTUNActivate(id)
	}
	if p.core != nil && p.step == "edit" {
		if handled, cmd := m.coreFieldAction(id); handled {
			return cmd
		}
	}
	if p.accessEditor() && p.step == "edit" {
		if p.copyCredentialField(id) != "" {
			return m.requestAccessCopy(id)
		}
		if p.kind == "auth" && m.activateProxyAuth(id) {
			return nil
		}
		if p.kind == "lan" && p.access.allowLAN && p.activateBindControl(id) {
			return textinput.Blink
		}
		switch id {
		case allowLANID:
			p.access.allowLAN = !p.access.allowLAN
			m.animateSwitch(id, p.access.allowLAN)
			p.access.bindMenu.dismiss()
			p.focus, p.reveal, p.err = id, true, ""
			return nil
		case randomSecretID:
			if field := p.field("ports.secret"); field != nil {
				field.SetValue(app.NewControllerSecret())
				field.CursorStart()
				p.err, p.plan = "", app.RuntimeSettingsPlan{}
				p.focus, p.reveal = id, true
			}
			return nil
		case controlEnabledID:
			p.access.controlEnabled = !p.access.controlEnabled
			m.animateSwitch(id, p.access.controlEnabled)
			if p.access.controlEnabled && strings.TrimSpace(p.field("ports.address").Value()) == "" && strings.TrimSpace(p.field("ports.https").Value()) == "" {
				p.field("ports.address").SetValue("127.0.0.1:9090")
			}
			p.focus, p.reveal, p.err = id, true, ""
			return nil
		case "ports.copyHTTPControl", "ports.copyHTTPSControl":
			return m.requestAccessCopy(id)
		case "ports.tlsSection", "ports.corsSection", "ports.advancedSection":
			p.access.sections[id] = !p.access.sections[id]
			p.focus, p.reveal = id, true
			return nil
		case "ports.private":
			if p.access.controlEnabled {
				p.access.private = !p.access.private
				m.animateSwitch(id, p.access.private)
				p.focus, p.reveal, p.err = id, true, ""
			}
			return nil
		case "ports.rulesReset":
			m.resetNetworkRules()
			return nil
		}
		if area := p.textarea(id); area != nil {
			p.focus, p.reveal = id, true
			return area.Focus()
		}
		if p.field(id) != nil {
			p.focus, p.reveal = id, true
			return textinput.Blink
		}
	}
	switch id {
	case "system.enable", "system.disable", "system.release", "system.cleanup":
		if p.open && p.kind == "system" && id == m.navigationOptions().networkView().DesktopAction() {
			m.closePorts()
			return m.systemProxyAction(id == "system.enable")
		}
	case "terminal.updateIntegration":
		return m.updateTerminalIntegration()
	case "terminal.ports":
		m.openTerminalPorts()
	case "terminal.default":
		if p.open && p.kind == "terminal" && p.step == "edit" {
			p.terminal.defaultEnabled = !p.terminal.defaultEnabled
			m.animateSwitch(id, p.terminal.defaultEnabled)
		}
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS":
		if target, ok := m.terminalCopyTarget(id, p); ok {
			p.focus, p.err = id, ""
			return m.requestProxyCopy(nil, "", &target)
		}
	case "terminal.viewApply", "terminal.viewRestore", "terminal.copyApply", "terminal.copyRestore", "terminal.copyHTTP", "terminal.copySOCKS":
		if p.kind == "terminal" && p.step == "edit" && !m.navigationOptions().networkView().HasAutomaticTerminal() {
			if id == "terminal.viewApply" || id == "terminal.viewRestore" {
				return m.viewManualCommand(id)
			}
			if value := m.manualClipboard(id); value != "" {
				return m.notifyCopyRequest(tea.SetClipboard(value), false)
			}
		}
	case "terminal.copyActivation":
		if p.open && p.kind == "terminal" && p.step == "edit" {
			if command := networkview.ActivationCommand(m.snapshot.TerminalProxy); command != "" {
				return m.notifyCopyRequest(tea.SetClipboard(command), false)
			}
		}
	case "ports.cancel", "ports.done":
		m.closePorts()
	case "ports.save":
		return m.preparePorts()
	case "ports.apply":
		if p.core != nil {
			return m.saveCoreEditor()
		}
		return m.applyPorts()
	case "ports.back":
		p.resumeEditing()
	case "ports.retry":
		if p.step == "load-error" {
			return m.loadPorts()
		}
		p.resumeEditing()
		return m.preparePorts()
	}
	return nil
}

func (m *Model) updatePortsInput(msg tea.Msg) tea.Cmd {
	if m.busy {
		return nil
	}
	return m.ports.updateInput(msg, m.locale)
}

func (m *Model) portsKey(k tea.KeyPressMsg) tea.Cmd {
	p := &m.ports
	key := k.String()
	if m.busy {
		if key == "esc" {
			m.cancelTask(false)
		}
		return nil
	}
	if p.kind != "" && key != "esc" && len(p.controls) == 0 {
		return nil
	}
	if (key == "enter" || key == "space" || key == " ") && !p.editingText() {
		if k.IsRepeat {
			return nil
		}
		if !m.targetVisible(p.focus) {
			p.reveal = true
			return nil
		}
	}
	action, cmd := p.handleKey(k, m.locale)
	if action != "" {
		return m.portsActivate(action)
	}
	return cmd
}

func (m *Model) portsMouse(event tea.MouseMsg) tea.Cmd {
	id, activate := m.ports.pointer(event, m.targets)
	m.hover = id
	if !activate {
		return nil
	}
	if id != m.ports.focus {
		m.ports.normalizeProxyZero()
	}
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if !strings.HasPrefix(id, bindOptionPrefix) {
		m.ports.pointerFocus = components.PointerFocus(id)
	}
	m.ports.focus = id
	return m.portsActivate(id)
}
