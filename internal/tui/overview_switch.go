package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
)

func (m *Model) applyOverviewSwitch(id string, on bool) tea.Cmd {
	switch id {
	case "core.toggle":
		return m.setCoreRunning(on)
	case "system.toggle":
		return m.systemProxyAction(on)
	case "terminal.toggle":
		return m.terminalProxyAction(on)
	case "tun.toggle":
		return m.tunAction(on)
	}
	return nil
}

func (m *Model) setCoreRunning(on bool) tea.Cmd {
	action := "stop"
	if on {
		action = "start"
	}
	backend, locale := m.backend, m.locale
	return m.beginServiceCommand(action, func(ctx context.Context) (bool, error) {
		// Inspect again inside the asynchronous operation. The fixed start/stop
		// intent must never invert a newer external state change.
		fresh, err := backend.Snapshot(ctx)
		if err != nil {
			return false, err
		}
		observed, _ := corestatus.Control(fresh, locale, "", false, false)
		if !observed.Toggle.Enabled() {
			return false, diagnostic.New("diagnostic.core.toggleChanged", "core status is unavailable or changing; wait for a confirmed state before toggling")
		}
		if observed.Toggle.On == on {
			return false, nil
		}
		return on && !fresh.HasRun, backend.Control(ctx, action)
	})
}

// Capture first-run eligibility at the actual command. Runtime updates may
// already mark HasRun before the command's own status read completes.
func (m *Model) beginServiceCommand(action string, work func(context.Context) (firstStart bool, err error)) tea.Cmd {
	success := m.tr("model.service_" + action + "_done")
	return m.beginAction(m.tr("model.service_"+action), func(ctx context.Context) resultMsg {
		firstStart, err := work(ctx)
		if err != nil {
			return resultMsg{err: err}
		}
		return resultMsg{firstStart: firstStart, success: success}
	}, notificationOperation{Key: "service." + action, Context: m.tr("notification.service." + action)})
}
