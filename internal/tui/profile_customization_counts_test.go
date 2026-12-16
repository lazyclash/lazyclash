package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestWorkspaceBadgeDoesNotTruncateLabelOrPartialCounts(t *testing.T) {
	m, _ := customizationFixtureModel(t)
	m.locale = i18n.New(i18n.Chinese)
	const label = "代理组" // Six display cells.
	both := profilepage.OverrideCount{Added: 10, Removed: 2}
	for _, tc := range []struct {
		name  string
		count profilepage.OverrideCount
		width int
		want  string
	}{
		{"fits", both, 13, "+10 −2"},
		{"one short", both, 12, ""},
		{"addition", profilepage.OverrideCount{Added: 10}, 10, "+10"},
		{"removal", profilepage.OverrideCount{Removed: 2}, 9, "−2"},
		{"zero", profilepage.OverrideCount{}, 20, ""},
		{"error", profilepage.OverrideCount{Unavailable: true}, 20, "计数不可用"},
		{"compact error", profilepage.OverrideCount{Unavailable: true}, 8, "!"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ansi.Strip(m.workspaceOperationNote(tc.count, label, theme.GridCardBackground, tc.width)); got != tc.want {
				t.Fatalf("badge=%q, want %q", got, tc.want)
			}
		})
	}
}

func TestWorkspaceRailSeparatesCurrentFocusAndHover(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m.theme, m.colorProfile, m.noColor = preferences.ThemeDark, colorprofile.TrueColor, false
	m, _ = update(m, tea.WindowSizeMsg{Width: 132, Height: 38})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	m, _ = update(m, special(tea.KeyTab))
	preview := findTarget(t, m, customizationRailPreview)
	local := findTarget(t, m, customizationAction(workspaceProfileItem))
	rules := findTarget(t, m, customizationAction(workspaceRulesItem))
	nodes := findTarget(t, m, customizationAction(workspaceProxiesItem))
	m, _ = update(m, tea.MouseMotionMsg{X: rules.X + 5, Y: rules.Y})
	screen := themeViewCells(m)
	for _, tc := range []struct {
		hit layout.Region
		bg  string
	}{
		{preview, theme.ModalRowSelected}, {local, theme.ModalRowHighlight},
		{rules, theme.ModalRowHover}, {nodes, modalBackground},
	} {
		if tc.hit.H != 1 {
			t.Fatalf("decoration expanded a navigation target: %+v", tc.hit)
		}
		expectThemeColor(t, tc.hit.ID, screen.CellAt(tc.hit.X, tc.hit.Y).Style.Bg, tc.bg)
	}
	if screen.CellAt(preview.X, preview.Y-1).Content != "▄" || screen.CellAt(preview.X, preview.Y+1).Content != "▀" ||
		screen.CellAt(local.X+1, local.Y).Content != "›" || rules.Y != local.Y+2 {
		t.Fatal("preview edges, keyboard marker or spacing missing")
	}
	shared := screen.CellAt(rules.X, rules.Y-1)
	if shared.Content != "▄" {
		t.Fatal("adjacent highlights did not share the spacer")
	}
	expectThemeColor(t, "upper half", shared.Style.Bg, theme.ModalRowHighlight)
	expectThemeColor(t, "lower half", shared.Style.Fg, theme.ModalRowHover)
	m, _ = update(m, tea.MouseClickMsg{X: rules.X + 5, Y: rules.Y - 1, Button: tea.MouseLeft})
	if page := m.profileDialogs.customization.Page; page.Name != "hub" || page.Focus != local.ID {
		t.Fatal("clicking a decorative half row changed the preview or focus")
	}
	m, _ = click(m, rules)
	if m.profileDialogs.customization.Page.Name != "delta-rules" {
		t.Fatal("click on the row did not select its preview")
	}
}

func TestWorkspaceRailKeepsFocusAcrossCompactAndScrolledLayouts(t *testing.T) {
	m, b := customizationFixtureModel(t)
	m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
	m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
	local := findTarget(t, m, customizationAction(workspaceProfileItem))
	rules := findTarget(t, m, customizationAction(workspaceRulesItem))
	if rules.Y != local.Y+1 {
		t.Fatal("short rail should have consecutive entries")
	}
	m, _ = update(m, tea.MouseMotionMsg{X: rules.X + 5, Y: rules.Y})
	m, _ = update(m, tea.MouseWheelMsg{X: rules.X + 5, Y: rules.Y, Button: tea.MouseWheelDown})
	if m.hover != "" || m.profileDialogs.customization.Page.Focus != local.ID {
		t.Fatal("wheel navigation kept the stale highlight or skipped an entry")
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 40, Height: 12}, {Width: 132, Height: 38}} {
		m, _ = update(m, size)
		if size.Width == 40 {
			m, _ = update(m, special(tea.KeyEnd))
		}
		global := findTarget(t, m, customizationAction(workspaceGlobalItem))
		if themeViewCells(m).CellAt(global.X+1, global.Y).Content != "›" {
			t.Fatalf("global override lost focus at %+v", size)
		}
	}
	if m.profileDialogs.customization.railTop != 0 {
		t.Fatal("rail remained scrolled after growing")
	}
}

func TestWorkspaceOperationRailSplitsScopesAndKeepsFocusAndInk(t *testing.T) {
	for _, tc := range []struct {
		name, palette string
		width, height int
		add, remove   string
		plain         bool
	}{
		{"split-dark", preferences.ThemeDark, 132, 38, theme.Success, theme.Error, false},
		{"compact-light", preferences.ThemeLight, 80, 24, theme.MistGreen, theme.MistRed, false},
		{"no-color", preferences.ThemeDark, 80, 24, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := customizationFixtureModel(t)
			m.locale = i18n.New(i18n.Chinese)
			m.theme, m.colorProfile, m.noColor = tc.palette, colorprofile.TrueColor, tc.plain
			b.saved.Documents.Rules = "append: ['DOMAIN,plus.invalid,DIRECT']\nremove: ['DOMAIN,a.invalid,DIRECT','DOMAIN,b.invalid,DIRECT']\n"
			b.saved.Documents.Proxies = "remove: [absent]"
			b.saved.Documents.Groups = "remove: [12]"
			m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			m = acceptCustomizationFixture(t, m, m.openProfileCustomization(b.snapshot.Applied, "profile.0"))
			rules := findTarget(t, m, customizationAction(2))
			local := findTarget(t, m, customizationAction(workspaceProfileItem))
			global := findTarget(t, m, customizationAction(workspaceGlobalItem))
			screen := ansi.Strip(m.View().Content)
			lines := strings.Split(screen, "\n")
			if strings.Contains(screen, "增量编辑") || !strings.Contains(lines[local.Y-2], "此订阅") ||
				rules.X != local.X || rules.Y != local.Y+2 || global.Y != rules.Y+8 ||
				!strings.Contains(lines[global.Y-2], "────────") {
				t.Fatalf("subscription rows were not grouped before the inherited section:\n%s", screen)
			}
			check := func(rule layout.Region) {
				t.Helper()
				face := ansi.Cut(strings.Split(ansi.Strip(m.View().Content), "\n")[rule.Y], rule.X, rule.X+rule.W)
				if !strings.Contains(face, "规则") || !strings.HasSuffix(face, "+1 −2 ") {
					t.Fatalf("missing right-aligned badges: %q", face)
				}
				if !tc.plain {
					canvas := themeViewCells(m)
					for i, ink := range []string{tc.add, tc.add, tc.remove, tc.remove} {
						if i >= 2 {
							i++ // Skip the one-cell separator between signed values.
						}
						cell := canvas.CellAt(rule.X+rule.W-6+i, rule.Y)
						expectThemeColor(t, "entire signed badge", cell.Style.Fg, ink)
						label := canvas.CellAt(rule.X+5, rule.Y)
						if cell.Style.Bg != label.Style.Bg {
							t.Fatal("badge introduced its own background")
						}
					}
				}
			}
			check(rules)
			if !strings.Contains(lines[findTarget(t, m, customizationAction(3)).Y], "−1") ||
				!strings.Contains(lines[findTarget(t, m, customizationAction(4)).Y], "计数不可用") {
				t.Fatal("removal-only and unavailable states were not rendered separately")
			}
			for range 2 {
				m, _ = update(m, special(tea.KeyDown))
			}
			if tc.width >= customizationWideWidth {
				rules = findTarget(t, m, customizationRailAction(false, 2))
				if m.profileDialogs.customization.Page.Name != "delta-rules" {
					t.Fatal("wide keyboard navigation did not select Rules")
				}
			} else {
				rules = findTarget(t, m, customizationAction(2))
				if m.profileDialogs.customization.Page.Name != "hub" {
					t.Fatal("compact keyboard navigation opened without Enter")
				}
			}
			check(rules)
			if marker := themeViewCells(m).CellAt(rules.X+1, rules.Y); marker.Content != "›" {
				t.Fatal("signed badges obscured the focused-row marker")
			}
		})
	}
}

func TestWorkspaceBadgesOnlyRefreshAfterSaving(t *testing.T) {
	m, b := customizationFixtureModel(t)
	b.saved.Documents.Rules = "append: ['DOMAIN,old.invalid,DIRECT']\n"
	m = openWorkspaceEditorFromCard(t, m, "rules")
	m, _ = click(m, findTarget(t, m, incrementalYAMLTab))
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	const edited = "prepend: ['DOMAIN,new1.invalid,DIRECT']\nappend: ['DOMAIN,new2.invalid,DIRECT']\nremove: ['DOMAIN,old.invalid,DIRECT']\n"
	m, _ = update(m, tea.PasteMsg{Content: edited})
	m, cmd := click(m, findTarget(t, m, incrementalFormTab))
	m = acceptCustomizationFixture(t, m, cmd)
	c := &m.profileDialogs.customization
	if !c.Dirty || c.Saved.Counts[0] != (profilepage.OverrideCount{Added: 1}) {
		t.Fatal("previewing a draft updated the saved-count cache")
	}
	m, cmd = click(m, findTarget(t, m, customSave))
	m = acceptCustomizationFixture(t, m, cmd)
	c = &m.profileDialogs.customization
	if c.Page.Name != "delta-rules" || c.Saved.Counts[0] != (profilepage.OverrideCount{Added: 2, Removed: 1}) ||
		!strings.Contains(ansi.Strip(m.View().Content), "+2 −1") {
		t.Fatal("saving did not refresh the declaration count in the same detail")
	}
}
