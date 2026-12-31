package network

import (
	"slices"
	"strings"
)

func (m Editor) StartPortLabel() string {
	if m.Panel.Step == "edit" {
		return m.Locale.T("ports.startConflict.save")
	}
	return m.Locale.T("ports.startConflict.use")
}

func (m Editor) Help(canConfigureTUN bool) string {
	p := m.Panel
	if strings.HasPrefix(p.Focus, "notification.close.") {
		return m.Locale.T("notification.hints.dismiss") + " · " + m.Locale.T("notification.hints.controls")
	}
	if m.Busy {
		return m.Locale.T("ports.busy_help")
	}
	if p.Kind == DNSQueryID {
		label := "dns.test"
		if p.Focus == "ports.cancel" {
			label = "profiles.close"
		}
		return m.Locale.T("navigation.hints.control", m.Locale.T(label))
	}
	if c := p.yamlControls(); c.modeID != "" {
		switch p.Focus {
		case c.textID:
			return m.Locale.T("yaml_editor.keys")
		case c.modeID:
			return m.Locale.T("navigation.hints.control", m.Locale.T(c.label()))
		}
	}
	if p.Kind == DNSOverrideID && p.Step == "edit" {
		switch {
		case strings.HasPrefix(p.Focus, rowPrefix):
			return m.Locale.T("dns.routeKeys")
		case p.Core.page == "dns.menu" || p.Core.page == "dns.pick":
			return m.Locale.T("dns.menuKeys")
		case strings.HasPrefix(p.Focus, scopePrefix):
			return m.Locale.T("dns.choiceKeys")
		case p.Focus == CoreEnabledID:
			return m.Locale.T("dns.formKeys")
		case p.Focus == addID:
			return m.Locale.T("navigation.hints.control", m.Locale.T("dns.add"))
		case p.Core.page != "" || p.Field(p.Focus) != nil:
			return m.Locale.T("dns.nextKeys")
		}
	}
	if p.Access.BindMenu.Open && p.Step == "edit" {
		return m.Locale.T("access.bindMenuKeys")
	}
	if key := CopyHint(p.Focus); key != "" {
		return m.Locale.T("navigation.hints.control", m.Locale.T(key))
	}
	if action := IntegrationAction(p.Focus); action != "" {
		return m.Locale.T("navigation.hints.control", m.Locale.T(IntegrationLabel(action)))
	}
	if p.Step == "edit" && p.Textarea(p.Focus) != nil {
		if p.Kind == "tun" {
			help := m.Locale.T("tun.settings.list")
			if p.Focus == tunExcludeID && p.TUN.Settings.Value("auto-route") == false {
				help += " · " + m.Locale.T("tun.settings.needsRoute")
			}
			return help
		}
		return m.Locale.T("navigation.hints.control", m.Locale.T("access.newLine"))
	}
	if (p.EditingAccess() || p.Kind == "terminal") && p.Step == "edit" && (p.Field(p.Focus) != nil || p.Focus == "ports.save") && !slices.Contains(p.Controls, "ports.save") {
		return m.Locale.T("navigation.hints.browse")
	}
	label := ""
	switch p.Focus {
	case DNSQueryID, AccessRulesID, ProxyAuthID:
		label = m.Locale.T(p.Focus)
	case CopyAddressID:
		label = m.Locale.T(p.copyAddressHint())
	case TerminalFormatID:
		label = m.Locale.T("network.manualConfig.format")
	case "terminalRemoval.cancel":
		label = m.Locale.T("ports.cancel")
	case "terminalRemoval.confirm":
		label = m.Locale.T("dashboard.network.removeIntegration")
	case "system.enable", "system.disable":
		label = m.Locale.T(p.Focus)
	case "ports.manual":
		label = m.Locale.T("ports.startConflict.manual")
	case "ports.start":
		label = m.StartPortLabel()
	case "ports.mixed", "ports.save":
		label = m.Locale.T("profile_settings.save")
		if p.StartConflict != nil {
			label = m.StartPortLabel()
		}
	case "ports.back":
		label = m.Locale.T("ports.back")
		if p.Step == "review" {
			label = m.Locale.T("ports.back_edit")
		}
	case "ports.cancel", "ports.done":
		label = m.Locale.T(p.Focus)
		if p.Kind == "system" {
			label = m.Locale.T("ports.back")
		} else if p.Kind == "terminal" && !slices.Contains(p.Controls, "terminal.default") || p.Kind == "bypass" && p.Step != "edit" || p.Kind == "tun" && !canConfigureTUN {
			label = m.Locale.T("profiles.close")
		}
	case "terminal.default", "ports.private", ControlEnabledID, AllowLANID, CoreEnabledID, TUNEnableID:
		label = m.Locale.T("network.tunConfig.toggle")
	case RandomSecretID:
		label = m.Locale.T("access.generateSecret")
	case "ports.rulesReset":
		label = m.Locale.T("access.rulesReset")
	case BindAllID:
		label = m.Locale.T("access.allInterfaces")
	case BindMenuID:
		label = m.Locale.T("access.bindChoose")
	case "ports.auth.add":
		label = m.Locale.T("access.authAdd")
	case TerminalBypassSection, SystemBypassSection, "ports.tlsSection", "ports.corsSection", "ports.advancedSection", AuthBypassID:
		label = m.Locale.T("access.expand")
		if p.Access.Sections[p.Focus] {
			label = m.Locale.T("access.collapse")
		}
	case "bypass.lan", "bypass.refresh":
		label = m.Locale.T(p.Focus)
	case "tun.grant", "tun.revoke", "tun.retry", "tun.clear", "tun.reauthorize":
		label = m.Locale.T(p.Focus)
	case "tun.reset":
		label = m.Locale.T("tun.settings.reset")
	case "ports.apply":
		label = m.Locale.T(p.ApplyLabelKey())
	case "ports.retry":
		label = m.Locale.T("ports.retry")
	default:
		if p.Kind == "tun" && strings.HasPrefix(p.Focus, tunFieldPrefix) {
			if p.tunChoices(p.Focus).Contains(p.Focus) {
				return m.Locale.T("dns.choiceKeys")
			}
			if p.Field(p.Focus) != nil {
				return m.Locale.T("tun.settings.inputKeys")
			}
			label = m.Locale.T("network.tunConfig.toggle")
		}
		if p.Kind == "proxy" && strings.HasSuffix(p.Focus, ".random") {
			label = m.Locale.T("access.randomPort")
		}
		if p.Kind == "proxy" && strings.HasSuffix(p.Focus, ".toggle") {
			label = m.Locale.T("network.tunConfig.toggle")
		}
		if strings.HasPrefix(p.Focus, ModePrefix) || strings.HasPrefix(p.Focus, IPv6Prefix) {
			return m.Locale.T("dns.choiceKeys")
		}
		if strings.HasPrefix(p.Focus, CopyAccountPrefix) {
			label = m.Locale.T("access.copyAddress")
		}
		if strings.HasPrefix(p.Focus, "ports.auth.remove.") {
			label = m.Locale.T("access.authRemove")
		}
		if p.Field(p.Focus) != nil {
			label = m.Locale.T("profile_settings.save")
		}
		if strings.HasSuffix(p.Focus, ".clear") {
			label = m.Locale.T("navigation.hints.clear")
		}
	}
	if label == "" {
		return m.Locale.T("navigation.hints.browse")
	}
	return m.Locale.T("navigation.hints.control", label)
}
