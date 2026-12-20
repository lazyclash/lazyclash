package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
)

func iconSettingsModel(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	t.Setenv("LAZYCLASH_ICONS", "")
	b.snapshot = settingsTestSnapshot()
	m := ready(b)
	m.page, m.focus, m.width, m.height = "settings", "settings.iconStyle", 120, 32
	m.layout()
	return m
}

func TestIconPreviewKeyboardAndMouse(t *testing.T) {
	b := &fakeBackend{}
	m := iconSettingsModel(t, b)
	directionCleanup(t, &m)
	before := findTarget(t, m, m.focus)
	m, _ = update(m, special(tea.KeyEnter))
	if !m.menu.SelectOpen("settings.iconStyle") || len(m.menu.Items()) != 2 || m.menu.SelectedItem().ID != preferences.IconsBasic {
		t.Fatalf("wrong icon settings menu: %+v", m.menu.Items())
	}
	m, _ = update(m, special(tea.KeyDown))
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != iconPreviewForm || m.busy || m.menu.IsOpen() || m.iconPreviewFocus != "icons.cancel" || m.icons() != components.BasicIcons {
		t.Fatalf("selecting Nerd Fonts must only open a preview: %s", ansi.Strip(m.screen))
	}
	for _, want := range []string{m.tr("settings.iconStyle.preview"), m.tr("tooltip.testLatency"), components.NerdIcons.Glyph(components.IconTest), components.NerdIcons.Glyph(components.IconConfig)} {
		if !strings.Contains(m.screen, want) {
			t.Fatalf("preview missing %q:\n%s", want, ansi.Strip(m.screen))
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != "" || m.busy || m.focus != "settings.iconStyle" || b.prefs.IconStyle != "" || findTarget(t, m, m.focus).X != before.X {
		t.Fatal("default action must close without saving and restore settings focus")
	}
	m, _ = click(m, findTarget(t, m, "settings.iconStyle"))
	m, _ = update(m, menuMouse(m.menu, 1, tea.MouseLeft))
	m, _ = update(m, special(tea.KeyTab))
	if m.iconPreviewFocus != "icons.confirm" {
		t.Fatal("tab did not reach confirmation")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || m.busy || b.prefs.IconStyle != "" {
		t.Fatal("Esc saved the preview")
	}
	m, _ = click(m, findTarget(t, m, "settings.iconStyle"))
	m, _ = update(m, menuMouse(m.menu, 1, tea.MouseLeft))
	m, cmd := click(m, findTarget(t, m, "icons.confirm"))
	if cmd == nil || !m.busy || m.form != "" || m.icons() != components.BasicIcons {
		t.Fatal("style changed before save completed")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.busy || m.iconStyle != preferences.IconsNerd || m.icons() != components.NerdIcons || b.prefs.IconStyle != preferences.IconsNerd || !strings.Contains(m.screen, components.NerdIcons.Glyph(components.IconDetail)) {
		t.Fatal("confirm did not persist and repaint")
	}
	m, _ = click(m, findTarget(t, m, "settings.iconStyle"))
	if m.menu.SelectedItem().ID != preferences.IconsNerd || !strings.Contains(m.screen, components.NerdIcons.Glyph(components.IconCheck)) {
		t.Fatal("menu lost current style or check")
	}
	m, cmd = update(m, menuMouse(m.menu, 0, tea.MouseLeft))
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if b.prefs.IconStyle != preferences.IconsBasic || m.icons() != components.BasicIcons || m.form != "" || !strings.Contains(m.screen, components.IconDetail) {
		t.Fatalf("Basic not restored: pref=%q active=%q form=%q busy=%t menu=%t\n%s", b.prefs.IconStyle, m.iconStyle, m.form, m.busy, m.menu.IsOpen(), ansi.Strip(m.screen))
	}
}

func TestIconPreviewLayout(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {40, 18}, {40, 16}, {24, 10}} {
			t.Run(fmt.Sprintf("%s/%dx%d", language, size[0], size[1]), func(t *testing.T) {
				m := iconSettingsModel(t, &fakeBackend{})
				directionCleanup(t, &m)
				m.locale = i18n.New(language)
				m.width, m.height = size[0], size[1]
				m.chooseIconStyle(preferences.IconsNerd)
				m.layout()
				for _, row := range strings.Split(m.screen, "\n") {
					if w := ansi.StringWidth(row); w > m.width {
						t.Fatalf("frame overflow: %d > %d: %q", w, m.width, ansi.Strip(row))
					}
				}
				if m.width < 32 {
					if m.targetVisible("icons.confirm") || m.iconPreviewAction("icons.confirm") != nil || m.busy {
						t.Fatal("hidden confirmation was actionable")
					}
				} else {
					findTarget(t, m, "icons.cancel")
					findTarget(t, m, "icons.confirm")
					for _, id := range []string{"dashboard.page.overview", "dashboard.page.settings", "tooltip.testLatency", "settings.iconStyle.config", "header.refresh", "settings.iconStyle.locate", "tooltip.copy", "yaml_editor.paste", "connections.pause", "connections.resume"} {
						if !strings.Contains(ansi.Strip(m.screen), m.tr(id)) {
							t.Fatalf("missing sample %q:\n%s", m.tr(id), ansi.Strip(m.screen))
						}
					}
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.form != "" || m.busy {
					t.Fatal("cannot leave preview")
				}
			})
		}
	}
}

func TestIconSaveFailureOrStaleResult(t *testing.T) {
	b := &fakeBackend{saveIconStyle: func(context.Context, string) error { return errors.New("disk full") }}
	m := iconSettingsModel(t, b)
	directionCleanup(t, &m)
	m.chooseIconStyle(preferences.IconsNerd)
	m.layout()
	m, _ = update(m, special(tea.KeyRight))
	m, cmd := update(m, special(tea.KeyEnter))
	if !m.busy || cmd == nil {
		t.Fatal("confirm should start saving")
	}
	m, _ = update(m, iconStyleSavedMsg{id: m.id - 1, style: preferences.IconsNerd})
	if !m.busy || m.iconStyle != preferences.IconsBasic {
		t.Fatal("stale save was applied")
	}
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if m.busy || m.iconStyle != preferences.IconsBasic || m.icons() != components.BasicIcons || !strings.Contains(m.failure, "disk full") {
		t.Fatalf("save failed: style=%s busy=%v failure=%q", m.iconStyle, m.busy, m.failure)
	}
}

func TestIconPreferenceAndTerminalOverride(t *testing.T) {
	for _, tc := range []struct{ saved, env, want string }{
		{"", "", preferences.IconsBasic},
		{preferences.IconsNerd, "", preferences.IconsNerd},
		{preferences.IconsNerd, "basic", preferences.IconsBasic},
		{preferences.IconsBasic, "nerd", preferences.IconsNerd},
		{preferences.IconsNerd, "auto", preferences.IconsNerd},
		{preferences.IconsNerd, "bad", preferences.IconsNerd},
	} {
		t.Setenv("LAZYCLASH_ICONS", tc.env)
		b := &fakeBackend{prefs: preferences.Values{IconStyle: tc.saved}}
		m := ready(b)
		directionCleanup(t, &m)
		m, cmd := update(m, tea.EnvMsg{"TERM=xterm-256color", "LAZYCLASH_SWITCH_STYLE=pixel"})
		if m.currentIconStyle() != tc.want || b.prefs.IconStyle != tc.saved || (m.icons() == components.NerdIcons) != (tc.want == preferences.IconsNerd) || cmd != nil {
			t.Errorf("saved=%s override=%s: style=%s, probe=%t", tc.saved, tc.env, m.currentIconStyle(), cmd != nil)
		}
	}
}

func TestIconBasicOverrideCanBeSaved(t *testing.T) {
	t.Setenv("LAZYCLASH_ICONS", preferences.IconsBasic)
	b := &fakeBackend{prefs: preferences.Values{IconStyle: preferences.IconsNerd}}
	m := ready(b)
	directionCleanup(t, &m)
	m.page = "settings"
	cmd := m.chooseIconStyle(preferences.IconsBasic)
	m, _ = update(m, inlineOperationMsg(t, cmd))
	if b.prefs.IconStyle != preferences.IconsBasic || m.iconOverride != "" || m.icons() != components.BasicIcons {
		t.Fatal("explicit selection did not replace the saved preference")
	}
}

func TestIconStyleIndependentOfSwitchGlyphs(t *testing.T) {
	for _, style := range []string{preferences.IconsBasic, preferences.IconsNerd} {
		m := iconSettingsModel(t, &fakeBackend{prefs: preferences.Values{IconStyle: style}})
		directionCleanup(t, &m)
		if cmd := m.chooseIconStyle("auto"); cmd != nil || m.busy || m.form != "" {
			t.Fatal("invalid icon style was accepted")
		}
		m, _ = update(m, tea.EnvMsg{"TERM=xterm-256color", "TERM_PROGRAM=Otty"})
		m, _ = update(m, uv.UnknownOscEvent("\x1b]7771;!;\x07"))
		m, _ = update(m, tea.EnvMsg{"TERM=tmux-256color"})
		shown := strings.Contains(m.screen, components.NerdIcons.Page("settings", true))
		if shown != (style == preferences.IconsNerd) || m.currentIconStyle() != style {
			t.Fatalf("terminal changed the selected icon style %q", style)
		}
	}
}
