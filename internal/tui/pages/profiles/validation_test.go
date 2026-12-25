package profiles

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestCancelSharesValidationRowAndKeyboardTarget(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		locale := i18n.New(lang)
		for _, width := range []int{24, 44, 90, 120} {
			for _, height := range []int{8, 32} {
				model := New(locale)
				check := Validation{Active: true, Background: true}
				v := View{Model: &model, Locale: locale, Ready: true, ViewportHeight: height,
					Focus:    CancelValidationPrefix + "1",
					Snapshot: app.Snapshot{Profiles: []string{"one", "two"}, ProfileDetails: []app.ProfileInfo{{ID: "one"}, {ID: "two"}}},
					Validation: func(id string) Validation {
						if id == "two" {
							return check
						}
						return Validation{}
					},
				}
				verify := func(progress string) {
					t.Helper()
					grid := v.Grid(width)
					block := v.Paint(grid, 0, grid.Total)
					hit, ok := layout.Find(block.Targets, v.Focus)
					keyboard, found := v.Target(width, v.Focus)
					if !ok || !found || hit != keyboard || hit.Y <= grid.Card(1).Anchor().Y || hit.Tooltip.MessageKey != "profiles.cancel_validation" {
						t.Fatalf("%s %dx%d: inconsistent cancel targets: %+v %+v", lang, width, height, hit, keyboard)
					}
					line := block.Lines[hit.Y]
					face := ansi.Strip(ansi.Cut(line, hit.X, hit.X+hit.W))
					if ansi.StringWidth(line) > width || !strings.Contains(face, "› "+locale.T("profiles.create_cancel")) ||
						!strings.Contains(ansi.Strip(line), progress) {
						t.Fatalf("%s %dx%d: %q missing progress %q or focused cancel %q", lang, width, height, ansi.Strip(line), progress, face)
					}
				}
				status := locale.T("profiles.validation_running")
				if width == 24 {
					status = string([]rune(status)[:3])
				}
				verify(status)
				v.Snapshot.ProfileDetails[1].Quota = &profile.Quota{UsedBytes: 20, TotalBytes: 80}
				verify(status)
				check.Download = download.Progress{Detail: "GeoSite.dat", Downloaded: 10, Total: 40}
				verify("25% ›")
				check.Download.Total = 0
				// With no percentage, keep the file name and the source visible.
				block := v.Card(1, v.Grid(width).CardWidth)
				if _, ok := layout.Find(block.Targets, v.Focus); !ok {
					t.Fatal("unknown-length download lost its cancel control")
				}
				if width >= 44 && !strings.Contains(ansi.Strip(strings.Join(block.Lines, "\n")), "GeoSite.dat") {
					t.Fatal("cancel obscured the download file name")
				}
				check = Validation{Active: true, Background: true, Canceling: true}
				if _, ok := v.Target(width, v.Focus); ok {
					t.Fatal("cancel remained actionable during cancellation")
				}
			}
		}
	}
}

func TestNarrowValidationKeepsCompleteGeoRouteAndFile(t *testing.T) {
	locale := i18n.New(i18n.English)
	model := New(locale)
	v := View{Model: &model, Locale: locale, Ready: true, Focus: CancelValidationPrefix + "0"}
	// A two-column grid at 120×32 leaves 41 cells inside each card.
	area := layout.Region{W: 41, H: 3}
	for _, n := range []int64{9, 46, 100} {
		p := download.Progress{Detail: "GeoSite.dat", Method: "accelerated", Downloaded: n, Total: 100}
		check := Validation{Active: true, Background: true, Download: p}
		details, hit := v.profileCardDetails(app.ProfileInfo{}, area, "", false, 0, check)
		for _, line := range details {
			if ansi.StringWidth(line) > area.W {
				t.Fatalf("progress exceeds the card: %q", ansi.Strip(line))
			}
		}
		text := ansi.Strip(strings.Join(details[:], "\n"))
		for _, want := range []string{"Downloading GeoData · GeoSite.dat", "Built-in · GitHub acceleration", fmt.Sprintf("%d%%", n), "B/s"} {
			if !strings.Contains(text, want) {
				t.Fatalf("missing %q in %q", want, text)
			}
		}
		if hit.ID != v.Focus || !strings.Contains(ansi.Strip(ansi.Cut(details[hit.Y], hit.X, hit.X+hit.W)), "Cancel") {
			t.Fatalf("cancel target does not match %q: %+v", text, hit)
		}
	}
}
