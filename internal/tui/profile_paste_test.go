package tui

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
)

func TestProfilePasteMouseInsertsAtCursor(t *testing.T) {
	for _, width := range []int{120, 60, 40, 24} {
		model := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 24)
		model.activate("profiles.url")
		model, _ = update(model, tea.PasteMsg{Content: "https://example.invalid/.yaml"})
		model, _ = update(model, special(tea.KeyEnd))
		for range len(".yaml") {
			model, _ = update(model, special(tea.KeyLeft))
		}
		field := findTarget(t, model, "profiles.url")
		paste := findTarget(t, model, "profiles.url.paste")
		if paste.Tooltip.MessageKey != "profiles.paste" || !paste.Tooltip.OnFocus {
			t.Fatal("expected the short paste action on hover and focus")
		}
		if width == 24 {
			if paste.Y != field.Y+field.H || paste.X+paste.W != field.X+field.W {
				t.Fatalf("narrow field did not wrap the paste button to its right edge: %+v %+v", field, paste)
			}
		} else if paste.Y != field.Y+1 || paste.X <= field.X+2+field.InputWidth || paste.X+paste.W >= field.X+field.W {
			t.Fatalf("width %d: paste button overlaps the editor or frame: %+v %+v", width, field, paste)
		}

		reply := tea.ClipboardMsg{Content: "测试-q123", Selection: ansi.SystemClipboard}
		model, _ = update(model, reply)
		if model.profilesUI.URL.Value() != "https://example.invalid/.yaml" {
			t.Fatal("an unsolicited clipboard reply changed the URL")
		}
		model, command := click(model, paste)
		if command == nil || model.profilesUI.PasteDeadline.IsZero() || model.focus != "profiles.url" {
			t.Fatalf("width %d: paste click did not request clipboard access and focus the URL", width)
		}
		model, _ = update(model, reply)
		if model.profilesUI.URL.Value() != "https://example.invalid/测试-q123.yaml" || model.busy || model.page != "profiles" ||
			model.focus != "profiles.url" || !model.profilesUI.PasteDeadline.IsZero() {
			t.Fatalf("width %d: reply did not edit the URL in place: %q", width, model.profilesUI.URL.Value())
		}
	}
}

func TestProfilePasteKeepsOriginalTarget(t *testing.T) {
	for _, width := range []int{24, 120} {
		for _, action := range []string{"move", "move back", "same position", "right click", "arrow", "text", "draft"} {
			t.Run(fmt.Sprintf("%d/%s", width, action), func(t *testing.T) {
				m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 24)
				defer m.stopRuntime()
				m.activate("profiles.url")
				m, _ = update(m, paste("a.yaml"), special(tea.KeyHome), special(tea.KeyRight))
				m, _ = clickTarget(t, m, "profiles.url.paste")
				if m.profilesUI.PasteDeadline.IsZero() || m.profilesUI.URL.Position() != 1 {
					t.Fatal("paste did not start after the first character")
				}
				p := findTarget(t, m, "profiles.url").InputOrigin()
				same := tea.MouseClickMsg{X: p.X + 1, Y: p.Y, Button: tea.MouseLeft}
				want := "a.yaml"
				switch action {
				case "move", "move back":
					m, _ = update(m, tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseLeft})
					if m.profilesUI.URL.Position() != 0 {
						t.Fatal("click did not move the caret")
					}
					if action == "move back" {
						m, _ = update(m, same)
					}
				case "same position":
					m, _ = update(m, same)
					want = "a-new.yaml"
				case "right click":
					m, _ = update(m, tea.MouseClickMsg{X: p.X, Y: p.Y, Button: tea.MouseRight})
					want = "a-new.yaml"
				case "arrow":
					m, _ = update(m, special(tea.KeyLeft))
				case "text":
					m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyExtended, Text: "中文"})
					want = "a中文.yaml"
				case "draft":
					// An input update outside InputKey can leave the caret unchanged.
					m.profilesUI.URL.SetValue("b.yaml")
					m.profilesUI.URL.SetCursor(1)
					want = "b.yaml"
				}
				if !m.profileDialogs.urlPastePending {
					t.Fatal("released the request before draining its reply")
				}
				m, _ = update(m, tea.ClipboardMsg{Content: "-new", Selection: ansi.SystemClipboard})
				if m.profilesUI.URL.Value() != want || m.profileDialogs.urlPastePending || m.profilesUI.PasteUnavailable || m.busy {
					t.Fatal("clipboard reply changed the wrong draft or lost a valid paste")
				}
			})
		}
	}
}

func TestProfilePasteFailurePreservesDraftAndAllowsTerminalPaste(t *testing.T) {
	for _, scenario := range []string{"empty reply", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			model := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 160, 24)
			model.activate("profiles.url")
			model, _ = update(model, tea.PasteMsg{Content: "https://example.invalid/"})
			model, _ = update(model, special(tea.KeyTab))
			model, _ = update(model, special(tea.KeyTab))
			model, _ = update(model, special(tea.KeyEnter))
			deadline := model.profilesUI.PasteDeadline
			if deadline.IsZero() || model.busy {
				t.Fatal("Enter on the paste button did not begin a clipboard request")
			}
			if scenario == "empty reply" {
				model, _ = update(model, tea.ClipboardMsg{Selection: ansi.SystemClipboard})
			} else {
				model, _ = update(model, profiles.PasteTimeout{Deadline: deadline})
			}
			model, _ = update(model, tea.ClipboardMsg{Content: "late", Selection: ansi.SystemClipboard})
			if model.profilesUI.URL.Value() != "https://example.invalid/" || model.busy {
				t.Fatal("clipboard failure changed the URL or submitted it")
			}
			if !strings.Contains(ansi.Strip(model.View().Content), model.tr("profiles.clipboard_unavailable")) {
				t.Fatalf("clipboard failure omitted the terminal shortcut hint:\n%s", ansi.Strip(model.View().Content))
			}

			model, _ = update(model, tea.PasteMsg{Content: "manual"})
			if model.profilesUI.URL.Value() != "https://example.invalid/manual" || model.profilesUI.PasteUnavailable {
				t.Fatal("terminal paste did not edit the URL and clear the clipboard hint")
			}
		})
	}
}

func TestProfilePasteChecksDeadlineBeforeTimerDelivery(t *testing.T) {
	for _, width := range []int{24, 120} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, width, 24)
				defer m.stopRuntime()
				m.activate("profiles.url")
				m, _ = update(m, paste("draft"))
				m, _ = clickTarget(t, m, "profiles.url.paste")
				deadline := m.profilesUI.PasteDeadline
				if deadline.IsZero() {
					t.Fatal("paste request did not start")
				}

				// The terminal response can be dequeued before the timeout event.
				time.Sleep(time.Until(deadline) + time.Millisecond)
				reply := tea.ClipboardMsg{Content: ".yaml", Selection: ansi.SystemClipboard}
				m, _ = update(m, reply)
				if m.profilesUI.URL.Value() != "draft" || !m.profilesUI.PasteUnavailable ||
					m.profileDialogs.urlPastePending || !m.profilesUI.PasteDeadline.IsZero() {
					t.Fatal("late response did not preserve the draft, offer fallback and release the request")
				}

				m, _ = clickTarget(t, m, "profiles.url.paste")
				m, _ = update(m, profiles.PasteTimeout{Deadline: deadline})
				time.Sleep(time.Until(m.profilesUI.PasteDeadline) - time.Millisecond)
				m, _ = update(m, reply)
				if m.profilesUI.URL.Value() != "draft.yaml" || m.profilesUI.PasteUnavailable || m.busy {
					t.Fatal("fresh response before the new deadline did not edit the draft")
				}
			})
		})
	}
}

func TestProfilePasteDiscardsAbandonedRequest(t *testing.T) {
	model := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 24)
	model, _ = clickTarget(t, model, "profiles.url.paste")
	oldDeadline := model.profilesUI.PasteDeadline
	model, _ = update(model, special(tea.KeyTab))
	model.activate("profiles.url")
	model, _ = update(model, tea.ClipboardMsg{Content: "abandoned", Selection: ansi.SystemClipboard})
	if model.profilesUI.URL.Value() != "" {
		t.Fatal("a reply after leaving and returning to the field changed the draft")
	}

	model, _ = clickTarget(t, model, "profiles.url.paste")
	model, _ = update(model, profiles.PasteTimeout{Deadline: oldDeadline})
	if model.profilesUI.PasteDeadline.IsZero() || model.profilesUI.PasteUnavailable {
		t.Fatal("an old timer ended the next request")
	}
	model, _ = update(model, tea.PasteMsg{Content: "manual"})
	model, _ = update(model, tea.ClipboardMsg{Content: "late", Selection: ansi.SystemClipboard})
	if model.profilesUI.URL.Value() != "manual" || model.profilesUI.PasteUnavailable {
		t.Fatal("a late reply interfered with terminal paste")
	}
}
