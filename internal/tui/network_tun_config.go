package tui

import (
	"errors"
	"io/fs"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type tunDraft struct {
	original, enabled bool
}

func (d tunDraft) changed() bool {
	return d.enabled != d.original
}

func (m *Model) canConfigureTUN() bool {
	return m.navigationOptions().networkView().CanEditTUN()
}

func (m *Model) networkTUNDocument(width int) (wizardDocument, []wizardButton, string) {
	d := wizardDocument{pointer: m.ports.pointerFocus, locale: m.locale, width: width, hover: m.hover, plain: m.buttonPlain(), busy: m.busy}
	view := m.navigationOptions().networkView()
	subtitle := m.tr("network.tunConfig.scope")
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	s := m.snapshot
	user := s.Capabilities.TUNScope == "uid"
	if !view.HostTUN() {
		subtitle = m.tr("tun.user_scope")
	}
	if ansi.StringWidth(m.tr(view.TUNSettingsTitleKey()))+2+ansi.StringWidth(subtitle) > width {
		d.hint(subtitle)
		subtitle = ""
	}
	if !s.Capabilities.TUN.Supported {
		d.line(m.tr("network.tunConfig.userHelp"))
		return d, buttons, subtitle
	}
	if issue := view.TUNIssue(); issue != "" {
		d.line(theme.Render(issue, theme.Warning, modalBackground, false))
		return d, buttons, subtitle
	}

	actual := m.tr("dashboard.status.unknown")
	if s.Service.Active {
		if s.TUNActual != nil {
			actual = m.tr("dashboard.control.off")
			if *s.TUNActual {
				actual = m.tr("dashboard.control.on")
			}
		}
	} else if s.Service.State == "inactive" || s.Service.State == "failed" {
		actual = m.tr("dashboard.status.stopped")
	}
	d.networkValue(m.tr("network.tunConfig.runtime"), actual)
	if user {
		auth := "tun.needs_grant"
		if s.Capabilities.TUNAuthorized {
			auth = "tun.granted"
		}
		d.networkValue(m.tr("tun.authorization"), m.tr(auth))
	}
	if view.TUNRoutingUnknown() && errors.Is(s.TUNDiagnostic, fs.ErrPermission) && s.TUNError == s.TUNDiagnostic.Error() {
		d.line(theme.Render(m.tr("network.tunConfig.routeDenied"), theme.Warning, modalBackground, false))
	} else if s.TUNError != "" {
		d.line(theme.Render(layout.Clean(m.locale.Diagnostic(s.TUNError, s.TUNDiagnostic)), theme.Warning, modalBackground, false))
	} else if s.Service.Active && s.TUNActual != nil && *s.TUNActual != s.TUN {
		d.line(theme.Render(m.tr("diagnostic.snapshot.tunMismatch"), theme.Warning, modalBackground, false))
	}
	d.space()
	m.accessControlSwitch(&d, "tun.policy", m.tr("network.tunConfig.policy"), m.ports.tun.enabled)
	d.line(m.tunImpact(s.Service.Active))
	d.hint(m.tr("network.tunConfig.preset"))
	buttons = []wizardButton{{"ports.cancel", m.tr("ports.cancel")}}
	if user && s.Capabilities.TUNAuthorized && !s.TUN && !m.ports.tun.enabled {
		buttons = append(buttons, wizardButton{"tun.revoke", m.tr("tun.revoke")})
	}
	buttons = append(buttons, wizardButton{"tun.save", m.tr("profile_settings.save")})
	return d, buttons, subtitle
}

func (m *Model) tunImpact(running bool) string {
	if running {
		return m.tr("network.tunConfig.live")
	}
	return m.tr("network.tunConfig.nextStart")
}

func (m *Model) networkTUNActivate(id string) tea.Cmd {
	if !m.ports.open || m.ports.kind != "tun" || m.busy || m.quitting {
		return nil
	}
	if !m.canConfigureTUN() {
		return nil
	}
	switch id {
	case "tun.policy":
		m.ports.tun.enabled = !m.ports.tun.enabled
		m.animateSwitch(id, m.ports.tun.enabled)
	case "tun.revoke":
		if m.snapshot.Capabilities.TUNScope != "uid" || !m.snapshot.Capabilities.TUNAuthorized || m.snapshot.TUN || m.ports.tun.enabled {
			return nil
		}
		m.closePorts()
		change := m.newTUNConfirmation(false)
		change.revoke = true
		m.form, m.tunFocus, m.tunConfirm = "tun-confirm", "tun.cancel", change
		m.input.Blur()
	case "tun.save":
		enabled := m.ports.tun.enabled
		changed := m.ports.tun.changed() && enabled != m.snapshot.TUN
		m.closePorts()
		if changed {
			return m.tunAction(enabled)
		}
	}
	return nil
}
