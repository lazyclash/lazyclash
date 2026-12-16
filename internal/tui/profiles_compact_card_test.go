package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/components"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileCompactPairKeepsSelectionAndFocusAcrossSidebar(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			m := profilesPreview(false)
			t.Cleanup(m.cancel)
			m.locale, m.colorProfile, m.noColor = i18n.New(lang), colorprofile.ASCII, true
			m.focus = "profile.1"
			m.snapshot.ProfileDetails[1].Name = strings.Repeat("常用订阅", 10)
			other := &m.snapshot.ProfileDetails[2]
			other.Name = strings.Repeat("Travel", 10)
			other.Validated = false
			other.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.ruleOutbound", Entry: 2}
			for _, width := range []int{114, 115, 122, 123, 115, 114} {
				m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 32})
				a, b := findTarget(t, m, "profile.0"), findTarget(t, m, "profile.1")
				if a.Y != b.Y || a.W < 44 || a.X+a.W+2 != b.X || a.H != b.H {
					t.Fatalf("width %d split the pair: %+v %+v", width, a, b)
				}
				if m.focus != b.ID || m.pageViews["profiles"].profile != other.ID || m.snapshot.Applied != "Everyday" {
					t.Fatalf("width %d moved focus or selection: %q / %q", width, m.focus, m.snapshot.Applied)
				}
				rows := strings.Split(ansi.Strip(m.screen), "\n")
				title := rows[a.Y+m.profileView().TopPadding()]
				left, right := ansi.Cut(title, a.X, a.X+a.W), ansi.Cut(title, b.X, b.X+b.W)
				if !strings.HasPrefix(left, "▌  常用") || strings.Contains(left, components.IconFocus) ||
					!strings.Contains(right, components.IconFocus+"Travel") || strings.Contains(right, "▌") ||
					strings.Contains(title, "Selected") || strings.Contains(title, "已选用") || strings.Contains(title, "✓") {
					t.Fatalf("width %d confused focus and selection: %q / %q", width, left, right)
				}
				if !strings.Contains(m.screen, m.tr("profiles.refresh_failed")) || !strings.Contains(m.screen, m.tr("profiles.validation_failed")) {
					t.Fatalf("width %d lost pending or failed status", width)
				}
				drag := findTarget(t, m, profilepage.DragPrefix+"0")
				refresh := findTarget(t, m, "profiles.refresh.0")
				if drag.X+drag.W >= refresh.X {
					t.Fatal("the update action became draggable")
				}
				assertCanvas(t, m.screen, width, m.height)
				assertRegions(t, m.targets, width, m.height)
			}
		})
	}
}

func TestProfileSelectionKeepsIdentityAfterReorder(t *testing.T) {
	for _, via := range []string{"menu", "mouse"} {
		t.Run(via, func(t *testing.T) {
			m, b := profileClickModel(t, true, false, false, false)
			b.snapshot.Profiles = append(b.snapshot.Profiles, "other")
			b.snapshot.ProfileDetails = append(b.snapshot.ProfileDetails, profileFixtures("other")...)
			m.adoptSnapshot(b.snapshot)
			m.locale, m.colorProfile, m.noColor = i18n.New(i18n.Chinese), colorprofile.ASCII, true
			m, _ = update(m, tea.WindowSizeMsg{Width: 115, Height: 32})
			m, _ = update(m, special(tea.KeyTab))
			if m.focus != "profiles.refresh.0" || !strings.HasPrefix(m.contextHelp(), "Enter 更新 · ") {
				t.Fatalf("Tab did not reach Update after the card: %s / %s", m.focus, m.contextHelp())
			}
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
			if m.focus != "profile.0" {
				t.Fatalf("Shift+Tab did not return to the card: %q", m.focus)
			}
			b.snapshot.Profiles = []string{"other", "p-stable-profile-id"}
			m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
			if m.focus != "profile.1" {
				t.Fatalf("focus lost its subscription on reorder: %s", m.focus)
			}
			var cmd tea.Cmd
			if via == "menu" {
				m, _ = update(m, key("m"))
				if !m.menu.IsOpen() || m.menu.Items()[m.menu.SelectedIndex()].Label != "选用" {
					t.Fatal("inactive card did not offer Use in its menu")
				}
				m, cmd = update(m, special(tea.KeyEnter))
			} else {
				m, cmd = click(m, findTarget(t, m, m.focus))
			}
			if !m.busy || m.profilesUI.Drag.Active() || m.snapshot.Applied != "default" {
				t.Fatal("Use did not queue a single action and disable the busy card")
			}
			m = finishProfileJob(t, m, cmd)
			if len(b.calls) != 1 || b.calls[0] != "p-stable-profile-id" || m.snapshot.Applied != b.calls[0] || m.focus != "profile.1" {
				t.Fatalf("Use applied %v, selected %q, focus %s", b.calls, m.snapshot.Applied, m.focus)
			}
		})
	}
}

func TestProfileCardsHaveNoInlineUseAction(t *testing.T) {
	m := profilesPreview(false)
	t.Cleanup(m.cancel)
	for _, name := range []string{"inactive", "selected", "unchecked", "failed", "missing core", "busy", "narrow"} {
		t.Run(name, func(t *testing.T) {
			view := m.profileView()
			info := &view.Snapshot.ProfileDetails[2]
			original := *info
			defer func() { *info = original }()
			width := 44
			switch name {
			case "selected":
				view.Snapshot.Applied = info.ID
			case "unchecked":
				info.Validated = false
			case "failed":
				info.ValidationFailure.Code = "diagnostic.config.validationGeoSite"
			case "missing core":
				view.Snapshot.Installed, view.NeedsCore = false, true
			case "busy":
				view.Busy = true
			case "narrow":
				width = 24
			}
			card := view.Card(1, width)
			title := ansi.Strip(card.Lines[view.TopPadding()])
			if strings.Contains(title, m.tr("profile_menu.use")) || strings.Contains(title, "Selected") || strings.Contains(title, "已选用") ||
				strings.Contains(title, "✓") || hasAction(card.Targets, "profiles.apply.1") || hasAction(view.Targets(width), "profiles.apply.1") {
				t.Fatalf("inline Use action or selection label remained: %q", title)
			}
		})
	}
}
