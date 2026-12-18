package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/components"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
)

func TestArrowPairsByControl(t *testing.T) {
	for _, tc := range []struct {
		name         string
		icon         func(bool) string
		closed, open string
	}{
		{"proxy group", proxies.GroupArrow, "⌄", "⌃"},
		{"select menu", components.SelectIcon, "▾", "▴"},
		{"nested settings and details", components.DisclosureIcon, "▸", "▾"},
	} {
		if closed, open := tc.icon(false), tc.icon(true); closed != tc.closed || open != tc.open {
			t.Errorf("%s arrows = %q/%q, want %q/%q", tc.name, closed, open, tc.closed, tc.open)
		}
		for _, icon := range []string{tc.icon(false), tc.icon(true)} {
			if ansi.StringWidth(icon) != 1 || ansi.StringWidthWc(icon) != 1 {
				t.Errorf("%s arrow %q must fit its single-cell slot", tc.name, icon)
			}
		}
	}
}

func TestTUIIconsOccupyOneCell(t *testing.T) {
	for _, icon := range []string{
		components.IconFocus, components.IconRefresh, components.IconMore, components.IconCopy, components.IconPaste,
		components.IconPause, components.IconResume,
		components.IconScrollUp, components.IconScrollDown, components.IconScrollBoth,
		proxies.IconBack, proxies.IconEnterGroup, proxies.IconLocate, proxies.IconSortDefault,
		profileRuntimeIcon, incrementalRestoreGlyph,
	} {
		if width := ansi.StringWidth(icon); width != 1 {
			t.Errorf("%q occupies %d grapheme cells, want 1", icon, width)
		}
		if width := ansi.StringWidthWc(icon); width != 1 {
			t.Errorf("%q occupies %d wcwidth cells, want 1", icon, width)
		}
	}
}
