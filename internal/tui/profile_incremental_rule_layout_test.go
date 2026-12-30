package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func TestIncrementalErrorFeedback(t *testing.T) {
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 16}, {Width: 80, Height: 24}} {
			t.Run(fmt.Sprintf("%s/%dx%d", lang, size.Width, size.Height), func(t *testing.T) {
				m, b := customizationFixtureModel(t)
				m.locale = i18n.New(lang)
				const policy = " DIRECT"
				b.saved.Edits.Proxies = []mihomo.OutboundEdit{{
					Name: policy, Action: mihomo.OutboundAdd,
					Fields: map[string]any{"type": "socks5", "server": "192.0.2.1", "port": 1080},
				}}
				m, _ = update(m, tea.WindowSizeMsg{Width: 100, Height: 32})
				m = openWorkspaceEditorFromCard(t, m, "rules")
				m, _ = update(m, size)
				c := &m.profileDialogs.customization
				check := func(key, focus string) {
					t.Helper()
					assertScreen(t, m, size.Width, size.Height)
					findTarget(t, m, focus)
					findTarget(t, m, overrides.BackID)
					if c.Page.Focus != focus || m.failure != m.tr(key) || !strings.Contains(compact(ansi.Strip(m.screen)), compact(m.failure)) {
						t.Errorf("missing full %s or lost editor focus", key)
					}
				}

				m, _ = clickTarget(t, m, overrides.RuleContentID)
				m, _ = update(m, paste("example.invalid"))
				m, _ = clickTarget(t, m, overrides.PolicyID)
				m, _ = update(m, special(tea.KeyHome))
				m, _ = chooseProfileMenuItem(t, m, policy)
				m, _ = clickTarget(t, m, overrides.PrependID)
				check("customization.rule_policy_space", overrides.PolicyID)
				m, _ = update(m, special(tea.KeyPgDown))
				findTarget(t, m, overrides.RowID(0))
				m, _ = update(m, special(tea.KeyPgUp))
				m, _ = clickTarget(t, m, overrides.PolicyID)
				m, _ = update(m, special(tea.KeyHome))
				m, _ = chooseProfileMenuItem(t, m, "DIRECT")
				if m.failure != "" || c.Editor.Target != "DIRECT" {
					t.Fatal("could not correct the policy after validation")
				}

				m.loadIncremental(t, b.snapshot.Applied, "rules")
				m, _ = click(m, otherIncrementalModeTab(t, m))
				const draft = "prepend: ['MATCH,DIRECT']"
				all := tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}
				m, _ = update(m, all, paste(draft), all, paste("bad\x00paste"))
				check("yaml_editor.paste_invalid", overrides.YAMLTextID)
				findTarget(t, m, overrides.SaveID)
				m, _ = update(m, tea.WindowSizeMsg{Width: size.Width, Height: 10})
				if hasAction(m.targets, overrides.SaveID) {
					t.Fatal("short window exposed a hidden save action")
				}
				m, _ = update(m, size)
				if c.Editor.YAML.SelectedText() != draft {
					t.Fatal("resize or rejected paste changed the selection")
				}
				m, _ = update(m, paste("append: []"))
				if m.failure != "" || c.Editor.YAML.Value() != "append: []" || b.saveCount != 0 {
					t.Fatal("could not replace the selection after a rejected paste")
				}
			})
		}
	}
}

func TestIncrementalRuleListDoesNotJumpWhenPreviewAddsStatus(t *testing.T) {
	for _, height := range []int{30, 31, 32, 44} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m, backend := customizationFixtureModel(t)
			var raw strings.Builder
			raw.WriteString("rules:\n  - DOMAIN,first.example.invalid,DIRECT\n")
			for i := range 18 {
				fmt.Fprintf(&raw, "  - DOMAIN,tail-%02d.example.invalid,DIRECT\n", i)
			}
			backend.saved.ProfileOverride = []byte(raw.String())
			backend.saved.HasProfileOverride, backend.saved.ProfileOverrideEnabled = true, true
			m, _ = update(m, tea.WindowSizeMsg{Width: 128, Height: height})
			m.loadIncremental(t, backend.snapshot.Applied, "rules")
			row := func() int {
				t.Helper()
				for y, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
					if strings.Contains(line, "first.exam") {
						return y
					}
				}
				t.Fatal("first rule not visible")
				return -1
			}
			start := row()
			for _, action := range []string{"remove", "restore"} {
				var cmd tea.Cmd
				m, cmd = clickTarget(t, m, overrides.RuleActions.ID(action, 0))
				if got := row(); !m.busy || got != start {
					t.Fatalf("%s preview: first row moved from %d to %d (busy=%t)", action, start, got, m.busy)
				}
				m.finishCustomization(t, cmd)
				if got := row(); got != start {
					t.Fatalf("%s finished: first row moved from %d to %d", action, start, got)
				}
			}
		})
	}
}

func TestIncrementalAddButtonsUseBoundaryArrows(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, category := range []string{"rules", "proxies", "groups"} {
			t.Run(lang+"/"+category, func(t *testing.T) {
				m, backend := customizationFixtureModel(t)
				m.locale = i18n.New(lang)
				m.loadIncremental(t, backend.snapshot.Applied, category)
				fillIncrementalAddLayoutFixture(&m, category)
				block := m.overrideView().AddButtons(40)
				if len(block.Targets) != 2 || block.Targets[0].ID != overrides.PrependID || block.Targets[1].ID != overrides.AppendID {
					t.Fatalf("unexpected add button targets: %+v", block.Targets)
				}
				for i, want := range []string{"⤒ ", "⤓ "} {
					line := ansi.Strip(block.Lines[block.Targets[i].Y])
					if !strings.Contains(line, want) || strings.ContainsAny(line, "↑↓") {
						t.Fatalf("button %d does not use %q: %q", i, want, line)
					}
				}
			})
		}
	}
}
