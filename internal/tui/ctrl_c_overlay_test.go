package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func ctrlCDraftConfirmation(t *testing.T, action string) Model {
	t.Helper()
	var m Model
	if action == deleteConfirm {
		m, _ = profileClickModel(t, true, false, true, false)
		m, _ = clickTarget(t, m, "profiles.url")
		m, _ = update(m, paste("unfinished"))
		m = profileMenuRightClick(t, m, "profile.0")
		m, _ = chooseProfileMenuItem(t, m, "delete")
	} else {
		var b *tunEditorBackend
		m, b = tunEditorModel(t, mihomo.TUNSettings{})
		m, _ = update(m, special(tea.KeyEnter), paste("Vpn1"), special(tea.KeyEnter))
		if action == "tun.confirm" {
			m.backend = &tunPermissionBackend{b.fakeBackend, func(bool, app.TUNReview) error { return nil }}
			m, _ = clickTarget(t, m, "tun.revoke")
		} else {
			m, _ = clickTarget(t, m, "ports.save")
		}
	}
	t.Cleanup(m.stopRuntime)
	m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m
}

func TestCtrlCNoticeShieldsCoveredActions(t *testing.T) {
	for _, tc := range []struct {
		action string
		height int
	}{
		{"tun.confirm", 21},
		{"ports.apply", 12},
		{deleteConfirm, 14},
	} {
		for _, method := range []string{"click", "enter"} {
			t.Run(tc.action+"/"+method, func(t *testing.T) {
				m := ctrlCDraftConfirmation(t, tc.action)
				if method == "enter" {
					m, _ = update(m, special(tea.KeyTab))
				}
				// Resizing after the first press wraps the hint over the last button.
				m, _ = update(m, ctrlC(), tea.WindowSizeMsg{Width: 24, Height: tc.height})
				hit := findTarget(t, m, tc.action)
				row := strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y]
				if m.ctrlQuit.hint != ctrlCDiscardHint || !strings.Contains(row, m.ctrlCHintLines(ctrlCDiscardHint)[0]) {
					t.Fatalf("expected the discard hint over %s, got %q", tc.action, row)
				}
				var input tea.Msg = special(tea.KeyEnter)
				if method == "click" {
					input = tea.MouseClickMsg{X: hit.X + hit.W/2, Y: hit.Y, Button: tea.MouseLeft}
				}
				m, _ = update(m, input)
				if m.ctrlQuit.hint != "" || m.busy || m.quitting || !m.ctrlCHasDraft() || !hasAction(m.targets, tc.action) {
					t.Fatal("input on the hint must only reveal the underlying action")
				}
				m, _ = update(m, input)
				if !m.busy {
					t.Fatal("visible action did not accept fresh input")
				}
				m.cancel()
			})
		}
	}
}

func TestCtrlCNoticeKeepsVisibleInput(t *testing.T) {
	small := tea.WindowSizeMsg{Width: 24, Height: 12}
	t.Run("click above hint", func(t *testing.T) {
		m := ctrlCDraftConfirmation(t, "ports.apply")
		m, _ = update(m, small, ctrlC())
		m, _ = clickTarget(t, m, "ports.back")
		if m.network.Step != "edit" || !m.ctrlCHasDraft() || m.ctrlQuit.hint != "" {
			t.Fatal("visible Back to edit did not preserve the draft")
		}
		m, _ = update(m, special(tea.KeyEnter), ctrlC(), key("2"), ctrlC(), key(" "))
		if m.network.TUN.Input.Value() != "Vpn12 " || m.ctrlQuit.hint != "" {
			t.Fatal("hint swallowed text input")
		}
	})
	for _, step := range []string{"enlarge", "expire", "quit"} {
		t.Run(step, func(t *testing.T) {
			m := ctrlCDraftConfirmation(t, "ports.apply")
			m, _ = update(m, special(tea.KeyTab), small, ctrlC())
			switch step {
			case "quit":
				m, _ = update(m, ctrlC())
				if !m.quitting || m.busy {
					t.Fatal("second Ctrl+C must confirm exit without saving")
				}
				return
			case "expire":
				m, _ = update(m, ctrlCExpired{m.ctrlQuit.deadline})
			case "enlarge":
				m, _ = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			}
			m, _ = update(m, special(tea.KeyEnter))
			if !m.busy {
				t.Fatal("uncovered Save button ignored Enter")
			}
			m.cancel()
		})
	}
}

func pressCoveredDialogButton(t *testing.T, m Model, id string, press tea.KeyPressMsg) Model {
	t.Helper()
	hit := findTarget(t, m, id)
	row := strings.Split(ansi.Strip(m.View().Content), "\n")[hit.Y]
	if m.ctrlQuit.hint == "" || !strings.Contains(row, m.ctrlCHintLines(m.ctrlQuit.hint)[0]) {
		t.Fatalf("expected exit hint over %s, got %q", id, row)
	}
	m, _ = update(m, press)
	if m.ctrlQuit.hint != "" || m.busy || m.quitting || !hasAction(m.targets, id) {
		t.Fatalf("%s fired the covered %s button", press, id)
	}
	return m
}

func TestCtrlCNoticeUsesCustomizationFocus(t *testing.T) {
	for _, action := range []string{"discard", "delete"} {
		for _, press := range []tea.KeyPressMsg{special(tea.KeyEnter), special(tea.KeySpace)} {
			t.Run(action+"/"+press.String(), func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				if action == "discard" {
					m = openWorkspaceEditorFromCard(t, m, "rules")
					m, _ = clickTarget(t, m, overrides.RuleContentID)
					m, _ = update(m, ctrlC(), key("x"), ctrlC(), key(" "), paste("draft"), special(tea.KeyEscape))
				} else {
					b.saved = app.ProfileCustomization{GlobalOverride: []byte("mode: rule\n"), GlobalOverrideEnabled: true, HasGlobalOverride: true}
					m, _ = clickTarget(t, m, "profiles.url")
					m, _ = update(m, paste("unfinished"))
					m = openGlobalOverrideThroughProfileForTest(t, m)
					m, _ = clickTarget(t, m, overrides.DeleteID)
				}
				m, _ = update(m, ctrlC(), special(tea.KeyTab), ctrlC(), tea.WindowSizeMsg{Width: 24, Height: 12})
				m = pressCoveredDialogButton(t, m, overrides.SaveID, press)
				if c := &m.profileDialogs.customization; c.Page.Name != "confirm" || c.Page.Focus != overrides.SaveID || !m.ctrlCHasDraft() {
					t.Fatal("dismissing the hint changed the confirmation or draft")
				}
				if action == "discard" {
					m, _ = update(m, ctrlC(), shiftTab(), special(tea.KeyEnter))
					if c := &m.profileDialogs.customization; c.Page.Name != "rules" || c.Editor.Input(overrides.RuleContentID).Value() != "x draft" {
						t.Fatal("returning to the editor lost text or focus")
					}
					return
				}
				m, cmd := update(m, press)
				m.finishCustomization(t, cmd)
				if b.overrideWrites != 1 || b.saved.HasGlobalOverride {
					t.Fatal("fresh activation did not delete the override once")
				}
			})
		}
	}
}

func TestCtrlCNoticeUsesPromptFocus(t *testing.T) {
	for _, tc := range []struct {
		action        string
		width, height int
	}{
		{"linger.confirm", 24, 20},
		{"terminalPrompt.confirm", 25, 13},
		{"profile-editor.retry", 24, 8},
	} {
		t.Run(tc.action, func(t *testing.T) {
			var m Model
			switch tc.action {
			case "linger.confirm":
				m, _ = lingerModel(t)
				m.keyHints.hidden = true
				m.layout()
				m, _ = update(m, special(tea.KeyEnter))
			case "profile-editor.retry":
				// Simulate the recovery prompt without opening a file or launching an editor.
				m, _ = profileClickModel(t, true, true, true, false)
				m.form, m.failure = "profile-document", "Could not save changes"
				m.profileDialogs.editor.action = editorRecoveryEdit
				m.keyHints.hidden = true
				m.layout()
			case "terminalPrompt.confirm":
				b := &terminalBackend{fakeBackend: hostTUNBackend()}
				b.snapshot.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash"}
				m = ready(b.fakeBackend)
				m.backend = b
				t.Cleanup(m.stopRuntime)
				m.keyHints.hidden = true
				m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32})
				m, _ = clickTarget(t, m, "terminal.toggle")
			}
			m, _ = update(m, special(tea.KeyTab), tea.WindowSizeMsg{Width: tc.width, Height: tc.height}, ctrlC())
			m = pressCoveredDialogButton(t, m, tc.action, special(tea.KeyEnter))
			m, _ = update(m, ctrlC(), tea.WindowSizeMsg{Width: 120, Height: 32}, special(tea.KeyEnter))
			if !m.busy {
				t.Fatal("visible confirmation lost focus after resize")
			}
			m.cancel()
		})
	}
}

func TestCtrlCNoticePreservesMemberMenuInput(t *testing.T) {
	m, b := overviewMemberFixture(t, 120, 32)
	t.Cleanup(m.stopRuntime)
	m, _ = update(m, special(tea.KeyEnter), ctrlC(), key("j"), ctrlC(), key("p"))
	if !m.menu.IsOpen() || len(m.menu.Items()) != 1 || m.menu.SelectedItem().ID != "JP 01" {
		t.Fatal("hint swallowed menu search")
	}
	m, cmd := update(m, ctrlC(), special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if b.selections != 1 || m.snapshot.Groups[0].Now != "JP 01" {
		t.Fatal("hint swallowed the visible menu selection")
	}
}
