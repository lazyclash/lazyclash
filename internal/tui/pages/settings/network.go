package settings

import (
	"net"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
)

// Desktop, shell and host each report their own management capability.
func NetworkCard(o Options, width int) Card {
	tr, s := o.Locale.T, o.Snapshot
	network := networkview.View{Snapshot: s, Locale: o.Locale, PendingOperation: o.PendingOperation, Busy: o.Busy, StateUnavailable: o.StateUnavailable}
	enabled := network.CanConfigure()
	var rows []settingsRow
	for _, detail := range network.Details() {
		var label, status string
		switch detail.Kind {
		case "terminal":
			label = tr("terminal.title")
			control := network.TerminalStatus()
			switch {
			case control.Message != "" || !network.TerminalSettled():
				status = control.Label()
			case s.TerminalDefault:
				status = tr("settings.network.defaultOn")
			default:
				status = tr("settings.network.defaultOff")
			}
		case "system":
			label = tr("dashboard.field.systemProxy")
			if network.HasDesktop() {
				status = network.DesktopStatus().Label()
			} else {
				status = tr("settings.network.bypassOnly")
			}
		case "tun":
			label = network.TUNLabel()
			if s.Capabilities.TUN.Supported {
				status = network.TUNStatus().Label()
			} else {
				status = tr("network.tunConfig.requiresSystem")
			}
		}
		if o.StateUnavailable {
			status = tr("dashboard.status.unknown")
		}
		rows = append(rows, settingsRow{label: label, control: settingsLink, rightAlign: true,
			actions: []action{{id: detail.ID, label: status + " " + settingsDetailChevron, enabled: enabled}}})
	}
	if len(rows) == 0 {
		return Card{}
	}
	return settingsSection(o, width, "settings.network", rows)
}

func LANAccessSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if !s.AllowLAN {
		return locale.T("dashboard.control.off")
	}
	address := s.ConfiguredBindAddress()
	if address == "*" {
		address = locale.T("settings.allAddresses")
	}
	return locale.T("dashboard.control.on") + " · " + address
}

func AccessRulesSummary(s app.RuntimeSettings, locale i18n.Localizer) string {
	if s.LANAllowedIPs == mihomo.DefaultLANAllowedIPs && s.LANDisallowedIPs == "" {
		return locale.T("access.rulesDefault")
	}
	if s.DeniesAllSources() {
		return locale.T("access.rulesDenyAll")
	}
	return locale.T("access.rulesCounts", len(strings.Fields(s.LANAllowedIPs)), len(strings.Fields(s.LANDisallowedIPs)))
}

func ControllerAddress(s app.RuntimeSettings) string {
	if s.ControllerPort == 0 {
		return ""
	}
	host := s.ControllerHost
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(s.ControllerPort))
}
