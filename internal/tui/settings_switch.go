package tui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (m *Model) saveAutostart(on bool, op notificationOperation) tea.Cmd {
	backend := m.backend
	return m.begin(m.tr("model.updating_autostart"), m.tr("model.autostart_saved"), func(ctx context.Context) error {
		return backend.SetAutostart(ctx, on)
	}, op)
}

func savingSettingsSwitch(page, operation string) bool {
	return page == "settings" && settingspage.IsSwitchSave(operation)
}

// Read the observed state without the transient busy/pending flags.
func (m *Model) observedSettingsSwitch(id string) (on, known bool) {
	if m.page != "settings" {
		return false, false
	}
	o := settingspage.Options{
		Snapshot: m.snapshot, Locale: m.locale, HideKeyHints: m.keyHints.hidden,
		StateUnavailable: !m.snapshotReady || m.snapshotStale,
	}
	control, ok := o.Switch(id)
	return control.On, ok && control.Enabled()
}

// The event already carries the requested UI value. Business commands translate
// it to the persisted representation and publish a fresh observation on return.
func (m *Model) applySettingsSwitch(id string, on bool) tea.Cmd {
	switch id {
	case settingspage.AllowLANToggleID:
		return m.openLANSettingsToggle(on)
	case settingspage.ExternalControlToggleID:
		return m.openExternalControlSettingsToggle(on)
	case "terminal.toggle", "system.toggle", "tun.toggle":
		return m.applyOverviewSwitch(id, on)
	case "key-hints.toggle":
		save := m.saveKeyHints(!on)
		if save == nil || m.page != "settings" {
			return save
		}
		generation := m.keyHints.generation
		return tea.Batch(save, tea.Tick(200*time.Millisecond, func(time.Time) tea.Msg {
			return keyHintsProgressMsg{generation}
		}))
	case settingspage.AutostartID:
		if !m.snapshot.Capabilities.Autostart.Supported {
			return nil
		}
		if on && settingspage.NeedsLinger(m.snapshot) {
			m.form, m.lingerFocus = lingerForm, "linger.cancel"
			m.failure = ""
			m.input.Blur()
			return nil
		}
		return m.saveAutostart(on, notificationOperation{Key: id, Context: m.tr("settings.automaticStart")})
	}
	key, current, value := settingspage.ToggleEdit(m.snapshot.CoreSettings, id, on)
	return m.saveCoreSetting(id, key, current, value)
}

func (m *Model) openLANSettingsToggle(on bool) tea.Cmd {
	cmd := m.openNetworkConfig("lan")
	if cmd == nil || !m.ports.open {
		return cmd
	}
	m.ports.pendingLANToggle = &on
	return cmd
}

func (m *Model) openExternalControlSettingsToggle(on bool) tea.Cmd {
	cmd := m.openNetworkConfig("control")
	if cmd == nil || !m.ports.open {
		return cmd
	}
	m.ports.pendingControlToggle = &on
	return cmd
}
