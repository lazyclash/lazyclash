package settings

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func installedOptions(language string) Options {
	o := Options{Locale: i18n.New(language), Tooltips: true}
	o.Snapshot = app.Snapshot{
		Installed: true, ConfigReady: true, Version: "v1.19.33",
		CoreSettings:    mihomo.DefaultGeneralSettings(),
		RuntimeSettings: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097},
		Capabilities:    app.Capabilities{Backend: service.SystemdBackend, Autostart: app.Capability{Supported: true}, Scope: "user", Runtime: app.Capability{Supported: true}},
		Service:         service.Status{State: "active", Active: true, EnableState: "enabled", Enabled: true, LingerKnown: true, Linger: true},
	}
	o.Snapshot.RuntimeSettings.LANAllowedIPs = mihomo.DefaultLANAllowedIPs
	return o
}

func TestSettingsHoverRowsRespectIndependentSwitchSaves(t *testing.T) {
	for _, saving := range []bool{false, true} {
		for _, hints := range []bool{false, true} {
			o := installedOptions(i18n.English)
			o.Busy, o.KeyHintsPending = saving, hints
			if saving {
				o.PendingOperation = ScrollbarsID
			}
			page := o.Layout(95)
			for id, enabled := range map[string]bool{
				"key-hints.toggle": !hints,
				ScrollbarsID:       !saving,
				"settings.theme":   !saving,
			} {
				_, hover := layout.Find(page.HoverRows, id)
				_, click := layout.Find(page.Targets, id)
				if hover != enabled || click != enabled {
					t.Errorf("saving=%t hints=%t %s: hover=%t click=%t, want %t", saving, hints, id, hover, click, enabled)
				}
			}
		}
	}
}

func TestSettingsGridKeepsSectionsStableAcrossServiceStates(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, size := range []struct{ width, height int }{{164, 49}, {164, 46}, {135, 45}, {135, 44}, {135, 40}, {135, 35}, {95, 32}, {80, 24}, {79, 24}, {36, 16}} {
			o := installedOptions(lang)
			o.BodyHeight = size.height - 4
			var sections []layout.Region
			for _, active := range []bool{true, false} {
				o.Snapshot.Service.Active = active
				page := o.Layout(size.width)
				if len(page.Sections) != 4 {
					t.Fatalf("%s/%v: expected all four cards, got %+v", lang, size, page.Sections)
				}
				if sections == nil {
					sections = page.Sections
				} else if !slices.Equal(sections, page.Sections) {
					t.Fatalf("%s/%v: active=%t moved cards: %+v to %+v", lang, size, active, sections, page.Sections)
				}
				if size.width >= ColumnsMinWidth {
					for _, start := range []int{0, 2} {
						a, b := sections[start], sections[start+1]
						if a.Y != b.Y || a.H != b.H || a.X != 0 || a.W+settingsColumnGap != b.X || b.X+b.W != size.width {
							t.Fatalf("%s/%v: misaligned cards: %+v %+v", lang, size, a, b)
						}
					}
				}
				for i, line := range page.Lines {
					if w := ansi.StringWidth(line); w != size.width {
						t.Fatalf("%s/%v: row %d width=%d: %q", lang, size, i, w, ansi.Strip(line))
					}
				}
				if size.height >= 32 && len(page.Lines) > size.height-4 {
					t.Fatalf("%s/%v: expected all cards to fit below the header and above the footer, got %d lines", lang, size, len(page.Lines))
				}
			}
		}
	}
}

func TestCoreSelectsDisplayTheConfigurationValues(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := installedOptions(lang)
		for id, want := range map[string][]string{
			"settings.logLevel": {"debug", "info", "warning", "error", "silent"},
		} {
			items := o.Select(id).Items
			if len(items) != len(want) {
				t.Fatalf("%s/%s: unexpected options %v", lang, id, items)
			}
			for i, item := range items {
				if item.ID != want[i] || item.Label != want[i] {
					t.Errorf("%s/%s: got %+v, want %q", lang, id, item, want[i])
				}
			}
		}
	}
}

func TestDNSOverrideUsesSavedSwitchAndGear(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		o := installedOptions(lang)
		for _, enabled := range []bool{false, true} {
			o.Snapshot.DNSOverride = mihomo.DNSOverride{Enabled: enabled, EnhancedMode: "fake-ip", Nameservers: "https://example.invalid/private-query"}
			control, ok := o.Switch(DNSOverrideToggleID)
			if !ok || !control.Enabled() || control.On != enabled {
				t.Fatalf("DNS override enabled=%t: unexpected switch %+v", enabled, control)
			}
			for _, width := range []int{36, 65} {
				card := Mihomo(o, width)
				gear, gearOK := layout.Find(card.Targets, "settings.dnsOverride")
				toggle, toggleOK := layout.Find(card.Targets, DNSOverrideToggleID)
				lan, lanOK := layout.Find(card.Targets, AllowLANToggleID)
				if !gearOK || !toggleOK || !lanOK || gear.Switch || !toggle.Switch || gear.Y != toggle.Y ||
					gear.X+gear.W >= toggle.X || toggle.X != lan.X || toggle.W != lan.W {
					t.Fatalf("%s/%d: expected a gear and aligned switches: %+v / %+v / %+v", lang, width, gear, toggle, lan)
				}
				row := ansi.Strip(card.Lines[gear.Y])
				if !strings.Contains(row, o.Locale.T(gear.ID)+" "+widget.TooltipIcon+" "+widget.IconAdjust) ||
					strings.Contains(row, settingsDetailChevron) || strings.Contains(strings.ToLower(row), "fake-ip") || strings.Contains(row, "example.invalid") {
					t.Fatalf("%s/%d: unexpected DNS row %q", lang, width, row)
				}
			}
		}
	}
}

func gridCard(o Options, index int) Card {
	page := o.Layout(164)
	section := page.Sections[index]
	card := Card{id: section.ID}
	for _, line := range page.Lines[section.Y : section.Y+section.H] {
		card.Lines = append(card.Lines, ansi.Cut(line, section.X, section.X+section.W))
	}
	return card
}

func TestSettingsUseOneRowSpacingWhenRoomy(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, height := range []int{45, 46, 49} {
			o := installedOptions(lang)
			o.BodyHeight = height - 4
			const step = 2
			// Check adjacent items in each group, including the short pairs
			// and the flat cards. A rendered row may have no action.
			check := func(card Card, skip int, sizes ...int) {
				t.Helper()
				var lines []int
				for y, line := range card.Lines {
					if strings.TrimSpace(ansi.Strip(line)) != "" {
						lines = append(lines, y)
					}
				}
				rows := lines[skip:]
				for i, size := range sizes {
					if i > 0 {
						rows = rows[1:] // next group heading
					}
					if len(rows) < size {
						t.Fatalf("%s/%d/%s: missing controls in %v", lang, height, card.id, lines)
					}
					for j, y := range rows[:size] {
						if j > 0 && y-rows[j-1] != step {
							t.Fatalf("%s/%d/%s: expected step %d in %v, all text rows %v", lang, height, card.id, step, rows[:size], lines)
						}
					}
					rows = rows[size:]
				}
				if len(rows) != 0 {
					t.Fatalf("%s/%d/%s: extra lines in %v", lang, height, card.id, lines)
				}
			}
			check(gridCard(o, 2), 1, 4)
			check(gridCard(o, 3), 1, 4)
			check(gridCard(o, 0), 1, 10)
			check(gridCard(o, 1), 1, 9)
		}
	}
}

func TestSpacingGrowsWithViewport(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		o := installedOptions(language)
		for height := 29; height <= 46; height++ {
			o.BodyHeight = height - 4
			page := o.Layout(132)
			if got, want := len(page.Lines), min(o.BodyHeight, 35); got != want {
				t.Fatalf("%s/%d: grid occupies %d rows, want %d", language, height, got, want)
			}
			if height < 38 {
				continue
			}
			y := func(id string) int {
				t.Helper()
				for _, hit := range page.Targets {
					if hit.ID == id {
						return hit.Y
					}
				}
				t.Fatalf("missing %s", id)
				return -1
			}
			for _, pair := range [][2]string{
				{"settings.language", "settings.startPage"}, {"settings.startPage", "settings.theme"},
				{"settings.theme", "settings.iconStyle"}, {"settings.iconStyle", "key-hints.toggle"},
				{"key-hints.toggle", ScrollbarsID}, {"settings.ipv6", "settings.unifiedDelay"},
				{"settings.unifiedDelay", "settings.logLevel"},
			} {
				if y(pair[1])-y(pair[0]) != 2 {
					t.Fatalf("%s/%d: expected a blank row between %v", language, height, pair)
				}
			}
		}
	}
}

func TestNearestSettingsRowPrefersUpperOnTie(t *testing.T) {
	candidates := []layout.Region{{Y: 2, H: 2}, {Y: 5, H: 1}}
	if hit := nearestSettingsRow(layout.Region{Y: 4, H: 1}, candidates); hit != candidates[0] {
		t.Fatalf("wrong row for equal distances: %+v", hit)
	}
}
