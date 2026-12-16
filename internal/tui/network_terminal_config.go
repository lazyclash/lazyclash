package tui

import (
	"net"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) activationCommand(d *wizardDocument, command string) {
	// Preserve spaces inside quoted paths, including at a soft line break.
	for line := range strings.SplitSeq(ansi.Hardwrap(layout.Clean(command), d.width, true), "\n") {
		d.lines = append(d.lines, theme.Render(line, theme.Info, modalBackground, false))
	}
	m.appendInlineCopy(d, "terminal.copyActivation")
}

func (m *Model) portsCopyButton(id string, enabled bool) layout.Block {
	enabled = enabled && !m.busy
	face := components.Button(components.IconCopy, components.ButtonOptions{
		Kind: components.ButtonIcon, Compact: true, Surface: modalBackground, Plain: m.buttonPlain(),
		Focused: m.ports.pointerFocus.Keyboard(m.ports.focus) == id, Hovered: m.hover == id, Disabled: !enabled,
	})
	button := layout.Block{Lines: []string{face}}
	if enabled {
		hit := layout.Region{ID: id, W: ansi.StringWidth(face), H: 1}
		tip := "tooltip.copy"
		if id == "terminal.copyCredentialHTTP" || id == "terminal.copyCredentialSOCKS" {
			// The copied address includes credentials not shown in the endpoint.
			tip = portsCopyHint(id)
		}
		button.Targets = []layout.Region{hit.WithTooltip(tip)}
	}
	return button
}

func (m *Model) appendInlineCopy(d *wizardDocument, id string) {
	button := m.portsCopyButton(id, true)
	face := button.Lines[0]
	x := ansi.StringWidth(d.lines[len(d.lines)-1])
	if x+ansi.StringWidth(face) > d.width {
		d.space()
		x = 0
	}
	y := len(d.lines) - 1
	d.lines[y] += face
	for _, hit := range button.Targets {
		hit.X, hit.Y = x, y
		d.targets = append(d.targets, hit)
	}
}

type terminalDraft struct {
	mixedPort                       int
	originalDefault, defaultEnabled bool
	bypass                          bypassDraft
}

func (t *terminalDraft) changed(savedPort int) bool {
	return t.mixedPort != savedPort || t.originalDefault != t.defaultEnabled || t.bypass.changed()
}

func (t *terminalDraft) preferences() (app.TerminalPreferences, app.TerminalPreferences) {
	value, _ := t.bypass.value() // Validated before the settings preflight.
	return app.TerminalPreferences{DefaultEnabled: t.originalDefault, Bypass: t.bypass.original},
		app.TerminalPreferences{DefaultEnabled: t.defaultEnabled, Bypass: value}
}

func (p *portsState) terminalProposal() app.RuntimeSettings {
	next := p.current
	next.MixedPort = p.terminal.mixedPort
	return next
}

func (p *portsState) stagingTerminalPort() bool {
	return p.kind == "proxy" && p.parent != nil
}

func (p *portsState) stageTerminalPort(port int) bool {
	if !p.stagingTerminalPort() {
		return false
	}
	p.parent.terminal.mixedPort, p.parent.err = port, ""
	return true
}

// Reuse the proxy editor, but only stage its mixed port. The terminal
// dialog owns the baseline and the single preflight/apply transaction.
func (m *Model) openTerminalPorts() {
	if !m.ports.open || m.ports.kind != "terminal" || m.ports.step != "edit" ||
		m.quitting || !m.snapshot.Installed || !m.navigationOptions().networkView().CanConfigure() {
		return
	}
	parent := m.ports
	parent.focus, parent.reveal = "terminal.ports", true
	p := newPortsState()
	p.open, p.kind, p.step, p.reveal = true, "proxy", "edit", true
	p.parent, p.current = &parent, parent.terminalProposal()
	m.ports = p
	m.initAccessDraft()
}

func (m *Model) terminalPortLabel(port int) string {
	if port == 0 {
		return m.tr("access.disabled")
	}
	return strconv.Itoa(port)
}

func (m *Model) terminalPortChange(d *wizardDocument) {
	p := &m.ports
	if p.current.MixedPort != p.terminal.mixedPort {
		d.pair(m.tr("access.mixed"), m.tr("ports.portChange", m.terminalPortLabel(p.current.MixedPort), m.terminalPortLabel(p.terminal.mixedPort)))
	}
}

func (m *Model) terminalReview(d *wizardDocument) {
	t := &m.ports.terminal
	m.terminalPortChange(d)
	if t.originalDefault != t.defaultEnabled {
		d.pair(m.tr("network.terminalConfig.default"), m.terminalDefaultLabel(t.defaultEnabled))
	}
	if t.bypass.changed() {
		value, _ := t.bypass.value()
		d.pair(m.tr("bypass.effective"), m.snapshot.TerminalBypass.Effective(t.bypass.scope, value))
	}
}

func (m *Model) terminalEndpoint(d *wizardDocument) {
	// Never present a configured or staged listener as a live address.
	port := m.manualPort()
	view := m.navigationOptions().networkView()
	if !view.HasAutomaticTerminal() {
		m.manualAddressControls(d)
		m.manualViewControls(d)
	} else if port > 0 {
		d.pair(m.tr("ports.proxy_address"), net.JoinHostPort(localproxy.Host, strconv.Itoa(port)))
	} else if !networkview.TerminalAuthMismatch(m.snapshot) {
		d.pair(m.tr("ports.proxy_address"), m.tr(view.ManualStatusKey()))
	}
	if saved := m.ports.current.MixedPort; saved != m.ports.terminal.mixedPort {
		m.terminalPortChange(d)
	} else if port == 0 || saved != port {
		d.pair(m.tr("network.terminalConfig.savedPort"), m.terminalPortLabel(saved))
	}
	if m.snapshot.Installed && view.CanConfigure() {
		d.control("terminal.ports", m.tr("settings.proxyPorts")+" ❯", m.ports.focus)
	}
}

func (m *Model) terminalConfigFields(d *wizardDocument) {
	status := m.snapshot.TerminalProxy
	if status.Shell != "" {
		d.pair(m.tr("network.terminalConfig.shell"), status.Shell)
	}
	view := m.navigationOptions().networkView()
	issue := view.TerminalIssue()
	state := status.State
	if state == "" {
		state = "unsupported"
	}
	switch {
	case view.StateUnavailable:
		d.pair(m.tr("network.terminalConfig.state"), m.tr("dashboard.status.unknown"))
	case networkview.TerminalAuthMismatch(m.snapshot):
		d.pair(m.tr("network.terminalConfig.state"), m.tr("dashboard.network.error"))
		d.line(theme.Render(m.tr("network.terminalConfig.authMismatch"), theme.Error, modalBackground, false))
		d.line(m.tr("network.terminalConfig.checkConfig"))
	case issue.Reason != "":
		d.pair(m.tr("network.terminalConfig.state"), m.tr(issue.Reason))
		if issue.Help != "" {
			d.line(m.tr(issue.Help))
		}
	case state == "unsupported":
		d.pair(m.tr("network.terminalConfig.state"), m.tr(view.ManualStatusKey()))
	case status.RevisionOnly:
		label := m.terminalDefaultLabel(status.Desired)
		d.pair(m.tr("network.terminalConfig.state"), m.tr("terminal.state.unchanged", label))
	default:
		d.pair(m.tr("network.terminalConfig.state"), m.tr("terminal.state."+state))
	}
	if m.snapshot.TerminalAuthRequired && m.snapshot.RuntimeSettings.ProxyUserCount > 0 && state != "unsupported" {
		d.line(m.tr("network.terminalConfig.authHelp"))
	}
	if detail := view.TerminalDiagnostic(); detail != "" {
		d.line(layout.Clean(detail))
	}
	if command := networkview.ActivationCommand(status); command != "" {
		m.activationCommand(d, command)
		d.line(m.tr("terminal.activation"))
	}
	p := &m.ports
	if m.canUpdateTerminalIntegration() {
		d.control("terminal.updateIntegration", m.tr("dashboard.network.updateIntegration"), p.focus)
	}
	m.terminalEndpoint(d)
	d.space()
	m.accessControlSwitch(d, "terminal.default", m.tr("network.terminalConfig.default"), p.terminal.defaultEnabled)
	d.line(m.tr("network.terminalConfig.defaultHelp"))
	d.space()
	m.bypassFields(d)
}
