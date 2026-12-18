package tui

import (
	"slices"
	"strings"
)

func (m *Model) notificationContextHelp() string {
	action := "details"
	switch {
	case strings.HasPrefix(m.focus, "notification.close."):
		action = "dismiss"
	case strings.HasPrefix(m.focus, "notification.cancel."):
		action = "cancel"
	}
	return m.tr("notification.hints."+action) + " · " + m.tr("notification.hints.controls")
}

func portsCopyHint(id string) string {
	switch id {
	case "ports.copyControlSecret":
		return "access.copySecret"
	case "ports.copyHTTPControl":
		return "access.copyHTTPControl"
	case "ports.copyHTTPSControl":
		return "access.copyHTTPSControl"
	case "terminal.copyApply":
		return "network.manualConfig.apply"
	case "terminal.copyRestore":
		return "network.manualConfig.restore"
	case "terminal.copyCredentialHTTP", "terminal.copyCredentialSOCKS", "terminal.copyHTTP", "terminal.copySOCKS":
		return "network.manualConfig." + strings.TrimPrefix(id, "terminal.")
	case "terminal.copyActivation":
		return "terminal.activationCopy"
	}
	if strings.HasPrefix(id, "ports.auth.copy.") {
		return "access.copyPassword"
	}
	return ""
}

func (m *Model) portsContextHelp() string {
	if strings.HasPrefix(m.ports.focus, "notification.close.") {
		return m.tr("notification.hints.dismiss") + " · " + m.tr("notification.hints.controls")
	}
	if m.busy {
		return m.tr("ports.busy_help")
	}
	if m.ports.access.bindMenu.open && m.ports.step == "edit" {
		return m.tr("access.bindMenuKeys")
	}
	if key := portsCopyHint(m.ports.focus); key != "" {
		return m.tr("navigation.hints.control", m.tr(key))
	}
	if m.ports.step == "edit" && m.ports.textarea(m.ports.focus) != nil {
		return m.tr("navigation.hints.control", m.tr("access.newLine"))
	}
	if (m.ports.accessEditor() || m.ports.kind == "terminal") && m.ports.step == "edit" && (m.ports.field(m.ports.focus) != nil || m.ports.focus == "ports.save") && !slices.Contains(m.ports.controls, "ports.save") {
		return m.tr("navigation.hints.browse")
	}
	label := ""
	switch m.ports.focus {
	case "terminal.updateIntegration":
		return m.tr("navigation.hints.control", m.tr("dashboard.network.updateIntegration"))
	case "system.enable", "system.disable", "system.release", "system.cleanup":
		label = m.tr(m.ports.focus)
	case "terminal.ports":
		label = m.tr("access.proxyTitle")
	case "terminal.viewApply":
		label = m.tr("network.manualConfig.viewApply")
	case "terminal.viewRestore":
		label = m.tr("network.manualConfig.viewRestore")
	case "ports.manual":
		label = m.tr("ports.startConflict.manual")
	case "ports.start":
		label = m.startPortLabel()
	case "ports.mixed", "ports.save":
		label = m.portsSaveLabel()
		if m.ports.startConflict != nil {
			label = m.startPortLabel()
		}
	case "ports.back":
		label = m.tr("ports.back")
		if m.ports.step == "review" {
			label = m.tr("ports.back_edit")
		}
	case "ports.cancel", "ports.done":
		label = m.tr(m.ports.focus)
		if m.ports.kind == "system" || m.ports.kind == "bypass" && m.ports.step != "edit" || m.ports.kind == "tun" && !m.canConfigureTUN() {
			label = m.tr("profiles.close")
		}
	case "terminal.default", "tun.policy", "ports.private", controlEnabledID, allowLANID, coreEnabledID:
		label = m.tr("network.tunConfig.toggle")
	case randomSecretID:
		label = m.tr("access.generateSecret")
	case "ports.rulesReset":
		label = m.tr("access.rulesReset")
	case bindAllID:
		label = m.tr("access.allInterfaces")
	case bindMenuID:
		label = m.tr("access.bindChoose")
	case "ports.auth.add":
		label = m.tr("access.authAdd")
	case terminalBypassSection, systemBypassSection, "ports.tlsSection", "ports.corsSection", "ports.advancedSection", proxyAuthBypass:
		label = m.tr("access.expand")
		if m.ports.access.sections[m.ports.focus] {
			label = m.tr("access.collapse")
		}
	case "bypass.lan", "bypass.refresh":
		label = m.tr(m.ports.focus)
	case "tun.revoke":
		label = m.tr("tun.revoke")
	case "tun.save":
		label = m.tr("profile_settings.save")
	case "ports.apply":
		label = m.tr(m.ports.applyLabel())
	case "ports.retry":
		label = m.tr("ports.retry")
	default:
		if strings.HasPrefix(m.ports.focus, modePrefix) || strings.HasPrefix(m.ports.focus, ipv6Prefix) {
			return m.tr("dns.choiceKeys")
		}
		if strings.HasPrefix(m.ports.focus, proxyCopyAccountPrefix) {
			label = m.tr("access.copyAddress")
		}
		if strings.HasPrefix(m.ports.focus, "ports.auth.remove.") {
			label = m.tr("access.authRemove")
		}
		if m.ports.field(m.ports.focus) != nil {
			label = m.tr("profile_settings.save")
		}
		if strings.HasSuffix(m.ports.focus, ".clear") {
			label = m.tr("navigation.hints.clear")
		}
	}
	if label == "" {
		return m.tr("navigation.hints.browse")
	}
	return m.tr("navigation.hints.control", label)
}

func (m *Model) profileDeleteContextHelp() string {
	label := m.tr("navigation.hints.continue")
	switch m.profileDialogs.deleteFocus {
	case "profile-delete.cancel":
		label = m.tr("profiles.create_cancel")
	case deleteChoice:
		label = m.tr("profiles.choose_replacement")
	case "profile-delete.confirm":
		label = m.tr("profiles.delete_confirm")
	}
	return m.tr("navigation.hints.control", label)
}
