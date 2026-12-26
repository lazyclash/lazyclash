package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestSettingsModalShadesRowsAndPaddingTogether(t *testing.T) {
	for _, mode := range []string{prefs.ThemeDark, prefs.ThemeLight} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256} {
			t.Run(mode+"/"+profile.String(), func(t *testing.T) {
				m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
				directionCleanup(t, &m)
				m.theme, m.noColor, m.colorProfile = mode, false, profile
				m.switchGlyphs = switchGlyphs{left: true, right: true}
				m.page, m.focus = "settings", settings.AdvancedID
				m.width, m.height = 237, 54
				m.layout()
				row := findTarget(t, m, settings.AdvancedID)
				before := themeViewCells(m)

				m, _ = update(m, special(tea.KeyEnter))
				covered := themeViewCells(m)
				label := covered.CellAt(row.X+2, row.Y)
				original := before.CellAt(row.X+2, row.Y)
				if label.Content != original.Content || label.Style.Fg == original.Style.Fg {
					t.Fatal("expected the settings label to remain visible and dimmed")
				}
				// The visible part of the trigger row should match the blank line above.
				panel := covered.CellAt(row.X, row.Y-1).Style.Bg
				for x := row.X; x < m.dialogBounds.X; x++ {
					if bg := covered.CellAt(x, row.Y).Style.Bg; bg != panel {
						t.Fatalf("row background at column %d = %v, want card background %v", x, bg, panel)
					}
				}
				m, _ = update(m, special(tea.KeyEscape))
				if m.focus != row.ID || !themeViewCells(m).CellAt(row.X, row.Y).Equal(before.CellAt(row.X, row.Y)) {
					t.Fatal("closing the modal did not restore the row's keyboard focus")
				}
			})
		}
	}
}

func TestSettingsModalKeepsDimmedCapsuleSwitchShape(t *testing.T) {
	m := ready(&fakeBackend{snapshot: settingsTestSnapshot()})
	directionCleanup(t, &m)
	m.noColor, m.colorProfile = false, colorprofile.TrueColor
	m.switchGlyphs = switchGlyphs{left: true, right: true}
	m.page, m.settings.Tab, m.focus = "settings", settings.Access, settings.AllowLANToggleID
	m.width, m.height = 160, 45
	m.layout()
	hit := findTarget(t, m, settings.AllowLANToggleID)

	m.openNetwork("lan")
	m.layout()
	row := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[hit.Y], hit.X, hit.X+hit.W))
	// The four track cells follow the switch's two-cell focus gutter.
	if want := "  \ue0b6\ue0b4 \ue0b4"; row != want {
		t.Fatalf("dimmed switch = %q, want capsule %q", row, want)
	}
	cells := themeViewCells(m)
	if cells.CellAt(hit.X+2, hit.Y).Style.Fg == cells.CellAt(hit.X+4, hit.Y).Style.Fg {
		t.Fatal("dimmed capsule lost thumb and rail contrast")
	}
}
