package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestSettingsSwitchSaveKeepsAllCellsStable(t *testing.T) {
	for _, tc := range []struct {
		id, style string
		pointer   bool
	}{
		{"settings.ipv6", "capsule", true},
		{settingspage.AutostartID, "pixel", false},
	} {
		t.Run(tc.id, func(t *testing.T) {
			m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
			directionCleanup(t, &m)
			m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settingspage.Network, tc.id, 160, 45
			m.settings.PointerFocus = tc.pointer
			m.noColor, m.colorProfile = false, colorprofile.TrueColor
			m.switchGlyphs, _ = detectSwitchGlyphs(tea.EnvMsg{"LAZYCLASH_SWITCH_STYLE=" + tc.style})
			m.layout()
			hit := findTarget(t, m, tc.id)
			before := themeViewCells(m)
			if tc.pointer {
				m, _ = click(m, hit)
			} else {
				m, _ = update(m, special(tea.KeySpace))
			}
			control, _ := m.navigationOptions().settingsView().Switch(tc.id)
			if !m.busy || m.focus != tc.id || !control.Pending || control.Enabled() {
				t.Fatal("save lost focus or left the switch enabled")
			}
			for _, id := range []string{tc.id, "settings.theme", "settings.tcpKeepAlive", settingsSectionsID, "start", "restart"} {
				if m.targetVisible(id) {
					t.Fatalf("save left %q actionable", id)
				}
			}
			if !m.targetVisible("key-hints.toggle") || !m.targetVisible(settingspage.Resources.ID()) {
				t.Fatal("save blocked independent preferences or tab navigation")
			}
			pending := themeViewCells(m)
			for y := range m.height {
				for x := range m.width {
					if !before.CellAt(x, y).Equal(pending.CellAt(x, y)) {
						t.Fatalf("save changed a cell before readback at (%d, %d)", x, y)
					}
				}
			}
			job := m.id
			m, _ = click(m, hit)
			m, _ = update(m, special(tea.KeySpace))
			if m.id != job || !m.busy {
				t.Fatal("repeated input replaced the in-flight save")
			}
			if len(m.notification.items) == 0 || m.notification.items[0].Kind != "working" {
				t.Fatal("missing progress feedback for slow saves")
			}
			m.notification.items[0].showAfter = time.Time{}
			m.layout()
			if len(m.notification.overlays) == 0 {
				t.Fatal("slow save did not display its progress notification")
			}
		})
	}
}

func TestSettingsSwitchRejectsRepeatedKeyAndUnobservedAutostart(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	m.page, m.focus = "settings", settingspage.AutostartID
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if m.busy {
		t.Fatal("repeated key started an autostart change")
	}
	m.snapshot.Service.EnableState = "unknown"
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || hasAction(m.targets, settingspage.AutostartID) {
		t.Fatal("unknown autostart state allowed a toggle")
	}
}
