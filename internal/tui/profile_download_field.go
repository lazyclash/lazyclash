package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

const profileProxyUpdatesID = "profile-settings.proxy-updates"

func (m *Model) profileProxyUpdatesVisible() bool {
	return m.form == "profile-settings" && m.profileDialogs.fields.remoteSource()
}

func (p *profileCreateState) effectiveProxyUpdates() bool {
	return p.remoteSource() && p.proxyUpdates
}

func (m *Model) profileProxyUpdateSwitch() components.Switch {
	return components.Switch{
		On:       m.profileDialogs.fields.effectiveProxyUpdates(),
		Disabled: !m.profileProxyUpdatesVisible() || m.profilesNeedCore() || m.busy || m.quitting,
	}
}

func (m *Model) renderProfileProxyUpdates(width int) layout.Block {
	return m.modalSwitchRow(profileProxyUpdatesID, m.tr("profile_settings.proxy_updates"), width,
		m.profileProxyUpdateSwitch(), m.dialogPointer.Keyboard(m.focus), layout.Tooltip{Owner: profileProxyUpdatesID, Text: m.tr("profile_settings.proxyHelp")})
}

func (m *Model) setProfileProxyUpdates(on bool) {
	m.profileCreateSetField(profileCreateProxyUpdates)
	if m.profileDialogs.fields.proxyUpdates != on {
		m.profileDialogs.fields.proxyUpdates = on
		m.animateSwitch(profileProxyUpdatesID, on)
	}
	m.failure = ""
}
