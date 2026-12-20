package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestSettingsColumnNavigation(t *testing.T) {
	model := func(t *testing.T, width, height int, focus string) Model {
		t.Helper()
		m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
		directionCleanup(t, &m)
		m.page, m.focus, m.width, m.height = "settings", focus, width, height
		m.revealContentFocus()
		m.layout()
		return m
	}
	move := func(t *testing.T, m Model, key tea.KeyPressMsg, want string) Model {
		t.Helper()
		next, _ := update(m, key)
		if next.focus != want || next.page != "settings" || next.form != "" || next.menu.IsOpen() || next.busy {
			t.Fatalf("%s from %q: focus=%q page=%q form=%q menu=%t busy=%t, want %q", key, m.focus, next.focus, next.page, next.form, next.menu.IsOpen(), next.busy, want)
		}
		return next
	}

	advanced := settingspage.AdvancedID
	t.Run("wide left column", func(t *testing.T) {
		m := model(t, 160, 45, "key-hints.toggle")
		m, _ = click(m, findTarget(t, m, "editor.configure"))
		m, _ = update(m, special(tea.KeyEscape))
		m = move(t, m, special(tea.KeyUp), "key-hints.toggle")
		m = move(t, m, key("j"), "editor.configure")
		if row := settingsPaintedTarget(t, m.screen, m.targets, m.focus); !strings.HasPrefix(row, "›") {
			t.Fatalf("keyboard navigation did not restore the editor row's focus arrow: %q", row)
		}
		ids := []string{"network", advanced, settingspage.AboutID, "network.terminalDetails", "network.systemDetails", "network.tunDetails", "network.bypassDetails"}
		for _, id := range ids {
			m = move(t, m, special(tea.KeyDown), id)
		}
		backward := []string{"tun.toggle"}
		for _, id := range slices.Backward(ids[:len(ids)-2]) {
			backward = append(backward, id)
		}
		for _, id := range backward {
			m = move(t, m, key("k"), id)
		}
		move(t, m, key("k"), "editor.configure")
	})
	t.Run("wide top boundaries and global Tab", func(t *testing.T) {
		m := model(t, 160, 45, "settings.language")
		m = move(t, m, key("k"), "settings.language")
		m = move(t, m, special(tea.KeyTab), "settings.startPage")
		m = move(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, "settings.language")
		m.focus = advanced
		m = move(t, m, special(tea.KeyTab), settingspage.AboutID)
		tab := settingspage.Access.ID()
		m = move(t, m, special(tea.KeyTab), tab)
		m = move(t, m, special(tea.KeyUp), tab)
		move(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, settingspage.AboutID)
	})
	t.Run("wide Tab follows card reading order", func(t *testing.T) {
		order := []string{"settings.externalControl", settingspage.ExternalControlToggleID, "network.terminalDetails", "network.systemDetails", "network.tunDetails", "tun.toggle", "network.bypassDetails",
			"install", settingspage.AutostartID, "start"}
		m := model(t, 160, 45, order[0])
		for _, id := range order[1:] {
			m = move(t, m, special(tea.KeyTab), id)
		}
		for _, id := range slices.Backward(order[:len(order)-1]) {
			m = move(t, m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}, id)
		}
	})
	t.Run("wide right column keeps TCP details and DNS together", func(t *testing.T) {
		m := model(t, 160, 45, settingspage.Access.ID())
		m.settings.Tab, m.focus = settingspage.Network, "settings.tcpKeepAlive"
		m.snapshot.CoreSettings.DisableKeepAlive = "on"
		m.layout()
		m = move(t, m, key("j"), "settings.unifiedDelay")
		m = move(t, m, key("j"), "settings.dnsOverride")
		m = move(t, m, key("j"), "settings.storeFakeIP")
		m = move(t, m, key("k"), "settings.dnsOverride")
		m = move(t, m, key("k"), "settings.unifiedDelay")
		move(t, m, key("k"), "settings.tcpKeepAlive")
	})
	t.Run("wide right column stops at its boundary", func(t *testing.T) {
		m := model(t, 160, 45, "settings.externalControl")
		for _, id := range []string{"install", settingspage.AutostartID, "start", "start"} {
			m = move(t, m, special(tea.KeyDown), id)
		}
	})
	t.Run("narrow crosses cards and reveals focus", func(t *testing.T) {
		m := model(t, 40, 10, advanced)
		before := m.scroll
		m = move(t, m, special(tea.KeyDown), settingspage.AboutID)
		m = move(t, m, special(tea.KeyDown), settingspage.Access.ID())
		m = move(t, m, key("j"), "runtime-settings")
		findTarget(t, m, "runtime-settings")
		if m.scroll <= before {
			t.Fatalf("focus moved into the next card without scrolling in the short viewport: %d → %d", before, m.scroll)
		}
		m = move(t, m, key("k"), settingspage.Access.ID())
		m = move(t, m, special(tea.KeyUp), settingspage.AboutID)
		move(t, m, special(tea.KeyUp), advanced)
	})
	t.Run("open controls own their keys", func(t *testing.T) {
		m := model(t, 160, 45, "settings.language")
		m, _ = update(m, special(tea.KeyEnter))
		m, _ = update(m, special(tea.KeyEnd))
		before := m.menu.SelectedIndex()
		m, _ = update(m, special(tea.KeyUp))
		if !m.menu.IsOpen() || m.menu.SelectedIndex() == before || m.focus != "settings.language" {
			t.Fatal("Up should move the dropdown cursor and keep focus on the trigger")
		}
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = click(m, findTarget(t, m, "editor.configure"))
		for _, letter := range "hjkl" {
			m, _ = update(m, key(string(letter)))
		}
		if m.form != "editor-preference" || m.input.Value() != "hjkl" || m.focus != "editor.configure" {
			t.Fatal("navigation letters should enter text when editing a command")
		}
	})
}
