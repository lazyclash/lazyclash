package tui

import (
	"context"
	"net"
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) systemProxyDocument(d *wizardDocument) []wizardButton {
	buttons := []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	o := m.navigationOptions()
	if !o.networkView().CanOpenSettings() || o.StateUnavailable {
		d.line(m.tr("dashboard.status.unavailable"))
		return buttons
	}
	desktop := o.networkView().HasDesktop()
	if desktop {
		m.systemProxyReadback(d)
		d.space()
	}
	d.hint(m.tr("system.scope"))
	if !desktop {
		d.space()
		d.line(m.tr("bypass.offline"))
	}
	if action := o.networkView().DesktopAction(); action != "" {
		buttons = append(buttons, wizardButton{action, m.tr(action)})
	}
	return buttons
}

func (m *Model) systemProxyReadback(d *wizardDocument) {
	o := m.navigationOptions()
	s := o.Snapshot.SystemProxy
	d.networkValue(m.tr("system.desktop"), s.Desktop)
	state := m.tr("dashboard.status.unknown")
	switch s.State {
	case "on", "off":
		state = m.tr("dashboard.network." + s.State)
	case "unavailable", "unapplied", "conflict":
		state = m.tr("system.state." + s.State)
	}
	d.networkValue(m.tr("dashboard.field.systemProxy"), state)
	if s.Port > 0 {
		d.networkValue(m.tr("ports.proxy_address"), net.JoinHostPort(localproxy.Host, strconv.Itoa(s.Port)))
	}
	if o.networkView().DesktopAction() == "system.release" {
		d.line(m.tr("system.keepExternal"))
	} else if s.Detail != "" {
		d.line(layout.Clean(m.locale.Detail(s.Detail)))
	} else if s.State == "off" && !s.CanEnable {
		d.line(m.tr("system.listenerRequired"))
	}
	if s.Desktop == "KDE Plasma" {
		d.line(m.tr("system.plasmaReload"))
	}
}

func (m *Model) systemProxyAction(enabled bool) tea.Cmd {
	backend, ok := m.backend.(interface {
		SetSystemProxy(context.Context, bool) error
	})
	if !ok {
		return nil
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	return m.begin(m.tr("system.updating"), m.tr("system.updated"), func(ctx context.Context) error {
		return backend.SetSystemProxy(ctx, enabled)
	}, notificationOperation{Key: "system-proxy:" + action, Context: m.tr("dashboard.field.systemProxy")})
}
