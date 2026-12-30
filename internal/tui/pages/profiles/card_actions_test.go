package profiles

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestProfileCardTooltipsFollowActionsNotGlyphs(t *testing.T) {
	v := View{}
	card := layout.Region{ID: "profile.3", W: 48, H: 5}
	for _, tc := range []struct{ id, tooltip string }{
		{"profiles.refresh.3", "profiles.update"},
		{"profiles.validate.3", ""},
	} {
		controls := v.profileCardControls(3, card.W, tc.id == "profiles.validate.3", false)
		controls[0].Label = controls[1].Label
		_, widths := v.profileCardActions(controls, theme.Panel)
		hits := v.appendProfileCardTargets(nil, card, controls, widths)
		if len(hits) != 3 || hits[0].ID != tc.id || hits[0].Tooltip.MessageKey != tc.tooltip ||
			hits[1].ID != "profiles.menu.3" || hits[1].Tooltip.MessageKey != "tooltip.profileMenu" ||
			hits[0].X+hits[0].W != hits[1].X || hits[2].ID != card.ID {
			t.Fatalf("%s: duplicate glyph mixed up card actions: %+v", tc.id, hits)
		}
	}
}

func TestProfileCardSubtitleHidesPrivateSources(t *testing.T) {
	locale := i18n.New(i18n.English)
	model := New(locale)
	v := View{Model: &model, Locale: locale, BodyWidth: 48, ViewportHeight: 20, Ready: true,
		Snapshot: app.Snapshot{Profiles: []string{"one"}, ProfileDetails: []app.ProfileInfo{{ID: "one", Name: "Daily", Kind: "remote", Validated: true}}}}
	for i, tc := range []struct{ description, origin, want string }{
		{"Office / HK", "example.invalid", "Office / HK"},
		{"https://example.invalid/private", "example.invalid", "example.invalid"},
		{strings.Repeat("x", 160) + " ~/private", "example.invalid", "example.invalid"},
		{"~/private", "/tmp/private", ""},
		{"", "example.invalid/private", ""},
	} {
		info := &v.Snapshot.ProfileDetails[0]
		info.Description, info.Origin = tc.description, tc.origin
		card := v.Card(0, 48)
		if strings.TrimSpace(ansi.Strip(card.Lines[2])) != tc.want || info.Description != tc.description || info.Origin != tc.origin {
			t.Errorf("case %d: incorrect subtitle or changed editable metadata", i)
		}
	}
}
