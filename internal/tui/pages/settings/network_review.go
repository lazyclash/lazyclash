package settings

import (
	"net"
	"strings"

	"github.com/nelvko/lazyclash/internal/app"
)

// SaveWarnings uses the prepared impact, including changes outside the visible fields.
func SaveWarnings(plan app.RuntimeSettingsPlan) []string {
	before, after := plan.Current, plan.Proposed
	var warnings []string
	if plan.RestartRequired {
		warnings = append(warnings, "ports.restart_warning")
	}
	if plan.SecretChanged {
		warnings = append(warnings, "ports.replaceKey")
	}
	opensLAN := hasOpenLANProxy(after) && !hasOpenLANProxy(before)
	if opensLAN {
		warnings = append(warnings, "ports.openLAN")
	}
	if hasProxyListener(before) && !hasProxyListener(after) {
		warnings = append(warnings, "ports.lastListener")
	}
	if (before.LANAllowedIPs != after.LANAllowedIPs || before.LANDisallowedIPs != after.LANDisallowedIPs) &&
		after.DeniesAllSources() && !before.DeniesAllSources() {
		warnings = append(warnings, "ports.denyAllSources")
	}
	beforeAuth := before.ProxyUserCount > 0 && !before.SkipsAuthForAllSources()
	afterAuth := after.ProxyUserCount > 0 && !after.SkipsAuthForAllSources()
	switch {
	case !beforeAuth && afterAuth:
		warnings = append(warnings, "ports.requireAuth")
	case before.ProxyUserCount > 0 && after.ProxyUserCount == 0:
		warnings = append(warnings, "ports.lastUser")
	case beforeAuth && !afterAuth && !opensLAN:
		warnings = append(warnings, "ports.bypassAuth")
	}
	return warnings
}

func unrestrictedLAN(settings app.RuntimeSettings) bool {
	address := settings.ConfiguredBindAddress()
	wildcard := address == "*" || net.ParseIP(strings.Trim(address, "[]")).IsUnspecified()
	return settings.AllowLAN && wildcard && settings.AllowsAllSources() &&
		(settings.ProxyUserCount == 0 || settings.SkipsAuthForAllSources())
}

func hasProxyListener(s app.RuntimeSettings) bool {
	return s.MixedPort > 0 || s.HTTPPort > 0 || s.SOCKSPort > 0
}

func hasOpenLANProxy(s app.RuntimeSettings) bool {
	return hasProxyListener(s) && unrestrictedLAN(s)
}
