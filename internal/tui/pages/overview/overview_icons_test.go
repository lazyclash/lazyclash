package overview

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func TestOverviewIconsPreserveInlineProfileName(t *testing.T) {
	o := compactOverviewFixture()
	o.Locale, o.ViewportHeight = i18n.New(i18n.Chinese), 27
	o.Snapshot.AppliedName = "日常订阅 · 工作与生活.yaml"
	title := o.Locale.T("dashboard.profile.active") + "  " + o.Snapshot.AppliedName
	// With the sidebar visible these correspond to 116x32 and 120x32.
	for _, width := range []int{90, 94} {
		for _, icons := range []components.Icons{components.BasicIcons, components.NerdIcons} {
			o.Icons = icons
			p := o.Page(width)
			hit := findTarget(t, p.Targets, "card.profiles")
			line := ansi.Strip(p.Lines[hit.Y])
			label := strings.TrimSpace(ansi.Cut(line, p.Cards[1].X, hit.X))
			link := ansi.Cut(line, hit.X, hit.X+hit.W)
			want := title
			if icons == components.NerdIcons && width == 94 {
				want = string(components.CardProfile) + "  " + title
			}
			if label != want || link != " "+icons.Glyph(components.IconLink)+" " {
				t.Fatalf("width %d, nerd=%v: unexpected subscription heading %q", width, icons, line)
			}
		}
	}
}
func TestOverviewIconsKeepHeadingActionsInPlace(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := compactOverviewFixture()
		o.Locale = i18n.New(lang)
		o.websites = make([]preferences.Website, 7) // Include the overflow action at every width.
		refresh := overviewControlButton{id: "ip.refresh", enabled: true}
		headings := func(icons components.Icons, width int) []layout.Block {
			o.Icons = icons
			refresh.label = icons.Glyph(components.IconRefresh)
			return []layout.Block{
				overviewWebsiteHeading(o, width),
				overviewIPHeading(o, width, "12:34", refresh),
				overviewTrafficHeading(o, width, o.Locale.T("dashboard.overview.trafficWaiting"), true),
			}
		}
		for width := 12; width <= 64; width++ {
			basic, nerd := headings(components.BasicIcons, width), headings(components.NerdIcons, width)
			for i, b := range basic {
				n := nerd[i]
				if len(b.Lines) != len(n.Lines) || !slices.Equal(b.Targets, n.Targets) {
					t.Fatalf("%s/%d: heading %d changed height or targets: %+v -> %+v", lang, width, i, b, n)
				}
			}
		}
	}
}
func TestOverviewIconsOnEmptyCards(t *testing.T) {
	o := View{Locale: i18n.New(i18n.English), Icons: components.NerdIcons}
	for _, tc := range []struct {
		render func(View, int) cardBlock
		icon   components.CardIcon
		key    string
	}{
		{overviewCoreCard, components.CardCore, "dashboard.overview.service"},
		{overviewProfileCard, components.CardProfile, "dashboard.profile.title"},
	} {
		lines := tc.render(o, 44).Lines
		if got := strings.TrimSpace(ansi.Strip(lines[1])); got != string(tc.icon)+"  "+o.Locale.T(tc.key) {
			t.Errorf("empty %s title: %q", tc.key, got)
		}
	}
}
func TestOverviewCardTitlesUseTheSameNerdGap(t *testing.T) {
	base := View{
		Locale: i18n.New(i18n.English),
		Model:  Model{websites: preferences.DefaultWebsites()},
		Snapshot: app.Snapshot{
			Installed: true,
			Service:   service.Status{Active: true, State: "active"},
		},
	}
	cases := []struct {
		name   string
		render func(View, int) cardBlock
		icon   components.CardIcon
		key    string
	}{
		{"core", overviewCoreCard, components.CardCore, "dashboard.overview.service"},
		{"profile", overviewProfileCard, components.CardProfile, "dashboard.profile.title"},
		{"network", overviewNetworkCard, components.CardNetwork, "dashboard.overview.network"},
		{"route", overviewModeCard, components.CardRoute, "dashboard.overview.route"},
		{"website", overviewWebsiteCard, components.CardLatency, "dashboard.website.title"},
		{"ip", overviewIPCard, components.CardIP, "dashboard.overview.ipInfo"},
		{"traffic", overviewTrafficCard, components.CardTraffic, "dashboard.traffic.title"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, icons := range []components.Icons{components.BasicIcons, components.NerdIcons} {
				o := base
				o.Icons = icons
				line := ansi.Strip(tc.render(o, 80).Lines[1])
				title := o.Locale.T(tc.key)
				if icons == components.NerdIcons {
					want := string(tc.icon) + icons.LeadingGap() + title
					if !strings.Contains(line, want) {
						t.Fatalf("Nerd title %q is missing its consistent icon gap in %q", want, line)
					}
				} else if !strings.Contains(line, title) || strings.Contains(line, string(tc.icon)) {
					t.Fatalf("basic title %q changed its card spacing in %q", title, line)
				}
			}
		})
	}
}
func TestOverviewWebsiteNamesKeepTheirInsetAcrossIconModes(t *testing.T) {
	site := preferences.DefaultWebsites()[0]
	base := View{
		Locale: i18n.New(i18n.English),
		Model:  Model{websites: []preferences.Website{site, preferences.DefaultWebsites()[1]}},
		Snapshot: app.Snapshot{
			Installed: true,
			Service:   service.Status{Active: true, State: "active"},
		},
	}
	for _, width := range []int{8, 12, 16, 20, 24} {
		var basic layout.Region
		for _, icons := range []components.Icons{components.BasicIcons, components.NerdIcons} {
			o := base
			o.Icons = icons
			cell := o.websiteCell(site, width, theme.Panel, 0)
			name := findTarget(t, cell.Targets, WebsiteDragID(site))
			if icons == components.BasicIcons {
				basic = name
				continue
			}
			if name.X != basic.X || name.W != basic.W {
				t.Fatalf("width %d: website name moved with Nerd Fonts: basic=%+v nerd=%+v", width, basic, name)
			}
			o.Hover = name.ID
			hovered := o.websiteCell(site, width, theme.Panel, 0)
			hit := findTarget(t, hovered.Targets, name.ID)
			wantGrip := layout.Pad(icons.Slot(components.IconGrip), icons.DragGripWidth())
			if got := ansi.Strip(ansi.Cut(hovered.Lines[0], hit.X, hit.X+hit.W)); got != wantGrip+site.Name {
				t.Fatalf("width %d: Nerd website grip gap changed: got %q want %q", width, got, wantGrip+site.Name)
			}
		}
	}
}

func TestOverviewNarrowCardsStayWithinCanvas(t *testing.T) {
	base := View{
		Locale: i18n.New(i18n.English),
		Model:  Model{websites: preferences.DefaultWebsites()},
		Snapshot: app.Snapshot{
			Installed: true,
			Service:   service.Status{Active: true, State: "active"},
		},
	}
	cards := []func(View, int) cardBlock{
		overviewCoreCard, overviewProfileCard, overviewNetworkCard, overviewModeCard,
		overviewWebsiteCard, overviewIPCard, overviewTrafficCard,
	}
	for width := 8; width <= 64; width++ {
		for _, render := range cards {
			basic, nerd := base, base
			basic.Icons, nerd.Icons = components.BasicIcons, components.NerdIcons
			b, n := render(basic, width), render(nerd, width)
			assertCanvas(t, strings.Join(b.Lines, "\n"), width, len(b.Lines))
			assertCanvas(t, strings.Join(n.Lines, "\n"), width, len(n.Lines))
		}
	}
}

func TestOverviewNarrowCardTitlesUseAvailableIconBudget(t *testing.T) {
	base := View{Locale: i18n.New(i18n.English)}
	cases := []struct {
		name string
		icon components.CardIcon
		key  string
	}{
		{"core", components.CardCore, "dashboard.overview.service"},
		{"profile", components.CardProfile, "dashboard.profile.title"},
		{"network", components.CardNetwork, "dashboard.overview.network"},
		{"route", components.CardRoute, "dashboard.overview.route"},
		{"website", components.CardLatency, "dashboard.website.title"},
		{"ip", components.CardIP, "dashboard.overview.ipInfo"},
		{"traffic", components.CardTraffic, "dashboard.traffic.title"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			title := base.Locale.T(tc.key)
			for width := 8; width <= 64; width++ {
				available := max(1, overviewInnerWidth(width)-headingLinkSpace)
				full := string(tc.icon) + components.NerdIcons.LeadingGap() + title
				got := components.NerdIcons.CardTitle(tc.icon, title, available)
				if ansi.StringWidth(full) > available && got != title {
					t.Fatalf("width %d kept an orphaned icon gap in %q", width, got)
				}
			}
		})
	}
}

func TestOverviewMonochromeCardLinkFocus(t *testing.T) {
	o := compactOverviewFixture()
	o.Locale, o.Icons, o.Monochrome = i18n.New(i18n.English), components.NerdIcons, true
	for _, state := range []struct{ focus, hover, arrow string }{
		{"", "", "\U000f0142"},
		{"core.manage", "", "\U000f013e"},
		{"", "core.manage", "\U000f013e"},
	} {
		o.Focus, o.Hover = state.focus, state.hover
		line := ansi.Strip(coreManagementHeading(o, 40).Lines[0])
		if ansi.StringWidth(line) != 40 || !strings.HasSuffix(line, state.arrow+" ") {
			t.Errorf("focus %q, hover %q: %q", state.focus, state.hover, line)
		}
	}
}
