package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const profileProxyUpdatesID = "profile-settings.proxy-updates"

func (m *Model) profileDownloadFieldsVisible() bool {
	fields := &m.profileDialogs.fields
	return fields.remoteSource() || strings.TrimSpace(fields.source.Value()) == ""
}

func (p *profileCreateState) effectiveTimeout() (int, error) {
	if !p.remoteSource() {
		return 0, nil
	}
	return prefs.ParseSubscriptionTimeout(p.timeout.Value())
}

func (m *Model) profileDownloadTimeout() (int, bool) {
	seconds, err := m.profileDialogs.fields.effectiveTimeout()
	if err != nil {
		m.profileCreateSetField(profileCreateTimeout)
		m.failure, m.profileDialogs.fields.invalid = m.localizeError(err), m.focus
		return 0, false
	}
	return seconds, true
}

func (p *profileCreateState) effectiveProxyUpdates() bool {
	return p.remoteSource() && p.proxyUpdates
}

func (m *Model) profileProxyUpdateSwitch() widget.Switch {
	return widget.Switch{
		On:       m.profileDownloadFieldsVisible() && m.profileDialogs.fields.proxyUpdates,
		Disabled: !m.profileDownloadFieldsVisible() || m.profilesNeedCore() || m.busy || m.quitting,
	}
}

func (m *Model) renderProfileProxyUpdates(width int) layout.Block {
	return m.modalRows().Switch(profileProxyUpdatesID, m.tr("profile_settings.proxy_updates"), width,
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
