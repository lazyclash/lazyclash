package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestSavedValidationFailureStaysInHeaderThroughRetry(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		t.Run(lang, func(t *testing.T) {
			saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "office-id", Name: "Office"}, AutoActivate: true}
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true},
				saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) { return saved, nil }}
			reject := func() error {
				info := saved.ProfileInfo
				info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.geoHTTP", Field: "GeoSite.dat", Entry: 503}
				b.snapshot.Profiles = []string{info.ID}
				b.snapshot.ProfileDetails = []app.ProfileInfo{info}
				return diag.New("diagnostic.profile.validate", "profile %s failed core validation", info.ID)
			}
			b.completeImport = func(context.Context, app.ProfileSaveResult) error {
				return diag.New("diagnostic.profile.firstImportNotApplied", "saved %s: %w", saved.Name, reject())
			}
			m := profileInteractionsModel(b, 80, 24)
			m.locale = i18n.New(lang)
			m.profilesUI.URL.SetValue("/tmp/Office.yaml")
			cmd := m.beginProfileURLImport()
			m = finishProfileJob(t, m, cmd)
			if len(m.notification.Items) != 1 || !m.notification.Items[0].Critical || m.notification.Items[0].Remaining != 0 {
				t.Fatal("first selection failure lost its severity")
			}
			check := func(message string) {
				t.Helper()
				if len(m.notification.Items) != 1 || len(m.notification.Overlays) != 1 {
					t.Fatalf("expected one visible failure: %+v", m.notification.Items)
				}
				card, g := m.notification.Overlays[0], dashboardGeometry(m.dashboardOptions())
				if card.Bounds.Y >= g.ContentY || card.Bounds.H != 1 || card.Bounds.X+card.Bounds.W != g.X+g.Width ||
					!strings.Contains(ansi.Strip(card.Content), message) || strings.Contains(ansi.Strip(card.Content), "503") {
					t.Fatalf("%dx%d: expected a single-line result in the top right, got %+v\n%s", m.width, m.height, card.Bounds, ansi.Strip(m.screen))
				}
				if m.width >= 80 && (strings.Count(ansi.Strip(m.screen), "HTTP 503") != 1 || !m.targetVisible("profiles.validate.0") ||
					!m.targetVisible(profiles.GeoMethodPrefix+saved.ID) || !m.targetVisible("profiles.update-all") || !m.targetVisible("profiles.url")) {
					t.Fatalf("diagnostic or actions obscured on the card:\n%s", ansi.Strip(m.screen))
				}
			}
			for _, size := range [][2]int{{160, 45}, {120, 32}, {48, 24}, {40, 16}, {20, 24}, {20, 12}, {80, 24}} {
				m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				want := m.tr("profiles.import_validation_failed", saved.Name)
				if size[0] == 20 && lang == i18n.English {
					want = m.tr("notification.error")
				} else if size[0] <= 40 {
					want = m.tr("profiles.validation_failed")
				}
				check(want)
			}
			// The saved diagnostic remains available away from the card.
			o := dashboardOptions{Page: "overview", Width: 80, Height: 24, Locale: m.locale, Notifications: m.notification.Items}
			other := notificationLayout(o)
			if len(other) != 1 || !strings.Contains(ansi.Strip(other[0].Content), "HTTP 503") {
				t.Fatal("leaving subscriptions lost the diagnostic")
			}
			b.validateSaved = func(context.Context, string) error { return reject() }
			m, cmd = clickTarget(t, m, "profiles.validate.0")
			if len(m.notification.Overlays) != 0 || !m.checkingProfile(saved.ID) {
				t.Fatal("retry progress still shows the previous failure")
			}
			m = finishProfileJob(t, m, cmd)
			check(m.tr("profiles.retry_validation_failed", saved.Name))
			retry := m.notification.Items[0]
			if retry.Critical || retry.Remaining != 8*time.Second || retry.Started.IsZero() {
				t.Fatalf("ordinary retry with a saved reason did not start the error timer: %+v", retry)
			}
			b.validateSaved = func(context.Context, string) error {
				b.snapshot.ProfileDetails = profileFixtures(saved.ID)
				return nil
			}
			m, cmd = clickTarget(t, m, "profiles.validate.0")
			m = finishProfileJob(t, m, cmd)
			m, _ = update(m, notice.Expired{ID: retry.ID, Generation: retry.Generation})
			if len(m.notification.Items) != 1 || m.notification.Items[0].Kind != "done" || strings.Contains(ansi.Strip(m.screen), "HTTP 503") {
				t.Fatalf("retry left a stale error: %+v", m.notification.Items)
			}
		})
	}
}

func TestLateValidationNoticeKeepsAReasonMissingFromTheCurrentCard(t *testing.T) {
	info := app.ProfileInfo{ID: "office", Name: "Office",
		ValidationFailure: profile.ValidationFailure{Code: "diagnostic.config.geoHTTP", Field: "GeoSite.dat", Entry: 502}}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{info.ID}, ProfileDetails: []app.ProfileInfo{info}}}
	m := profileInteractionsModel(b, 120, 32)
	b.validateSaved = func(context.Context, string) error {
		info.ValidationFailure.Entry = 503
		b.snapshot.ProfileDetails = []app.ProfileInfo{info}
		return diag.New("diagnostic.profile.validate", "profile %s failed core validation", info.ID)
	}
	late := profileJobMessage(t, m.beginProfileValidation(info.ID))
	m.stopCoreStatus() // A newer observation prevents adopting this check's snapshot.
	m, _ = update(m, late)
	item := m.notification.Items[0]
	if item.Kind != "error" || item.Critical || item.Remaining != 0 || item.DetailsInline("profiles") ||
		!strings.Contains(ansi.Strip(m.notification.Overlays[0].Content), "HTTP 503") {
		t.Fatalf("the card's older diagnostic hid or expired the new cause: %+v", item)
	}
}

func TestSubscriptionToolbarLeavesRoomForUpdateNotifications(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {139, 38}, {120, 32}, {80, 24}, {40, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := profileNavigationModel(size[0], size[1])
			m.locale = i18n.New(i18n.Chinese)
			m.profilesUI.URL.SetValue("https://example.test/feed")
			for _, item := range []notice.Item{
				{ID: 1, Page: "profiles", Kind: "working", Message: "正在更新配置…"},
				{ID: 1, Page: "profiles", Kind: "error", Context: "全部更新", StandaloneFailure: true, Message: "2 项失败", Details: "MarukoMihomo (1)：订阅下载失败\nMarukoMihomo：订阅下载失败"},
			} {
				m.busy = item.Kind == "working"
				m.notification.Items = []notice.Item{item}
				m.layout()
				if len(m.notification.Overlays) != 1 {
					t.Fatalf("expected one %s notification", item.Kind)
				}
				card := m.notification.Overlays[0]
				if m.busy && size[0] == 139 && card.Bounds.Y != 1 {
					t.Errorf("the progress card beside the address field begins on row %d, want 1", card.Bounds.Y)
				}
				if !m.busy && (size[0] == 139 || size[0] == 40) {
					field, create := findTarget(t, m, "profiles.url"), findTarget(t, m, "profiles.create")
					if wantY := max(field.Y+field.H, create.Y+create.H); card.Bounds.Y != wantY {
						t.Errorf("the report should begin directly below the toolbar on row %d, got %d", wantY, card.Bounds.Y)
					}
				}
				rows := strings.Split(ansi.Strip(card.Content), "\n")
				if len(card.IDs) != 1 || hasAction(card.Targets, "notification.details.1") ||
					strings.TrimSpace(rows[0]+rows[len(rows)-1]) != "" {
					t.Errorf("%s should show its full text and vertical padding, got %+v:\n%s", item.Kind, card.Bounds, strings.Join(rows, "\n"))
				}
				if !hasAction(card.Targets, "notification.close.1") || hasAction(card.Targets, "notification.cancel.1") != m.busy {
					t.Errorf("%s has incorrect controls: %+v", item.Kind, card.Targets)
				}
				if !m.busy {
					text := strings.Join(strings.Fields(strings.ReplaceAll(strings.Join(rows, ""), "×", "")), "")
					if !strings.Contains(text, "2项失败") || strings.Count(text, "订阅下载失败") != 2 {
						t.Errorf("incomplete update report: %s", text)
					}
					for _, id := range []string{"profiles.update-all", "profiles.url", "profiles.url.paste", "profiles.url.clear", "profiles.add", "profiles.create"} {
						findTarget(t, m, id)
					}
				}
			}
		})
	}
}

func TestShortSubscriptionNoticeStaysAboveToolbarWithTopMargin(t *testing.T) {
	m := profileNavigationModel(80, 24)
	m.locale = i18n.New(i18n.Chinese)
	m.notification.Items = []notice.Item{{ID: 1, Kind: "done", Message: "已更新"}}
	m.layout()
	cards := m.notification.Overlays
	if len(cards) != 1 || cards[0].Bounds.Y != 1 || len(cards[0].IDs) != 1 {
		t.Fatalf("a short confirmation belongs in the header with one row of margin: %+v", cards)
	}
}

func TestSubscriptionNoticePrefersCompleteTextWhenOnlyTwoRowsFit(t *testing.T) {
	o := dashboardOptions{Page: "profiles", Width: 90, Height: 9, Locale: i18n.New(i18n.English),
		Notifications: []notice.Item{{ID: 1, Kind: "error", Message: "Refresh failed", Details: "Connection timed out"}}}
	g := dashboardGeometry(o)
	// Two rows above the toolbar, one below it and none beside it.
	o.Body.Targets = []layout.Region{{ID: "profiles.url", W: g.Width, H: dashboardContentBottom(o) - g.Y - 1}}
	cards := notificationLayout(o)
	if len(cards) != 1 || cards[0].Bounds.Y != 0 || cards[0].Bounds.H != 2 || len(cards[0].IDs) != 1 ||
		!strings.Contains(ansi.Strip(cards[0].Content), "Connection timed out") {
		t.Fatalf("the two-line report was folded despite fitting above the toolbar: %+v", cards)
	}
}

func TestSubscriptionUpdateKeepsPaddingAfterScrollingPastToolbar(t *testing.T) {
	m := profileNavigationModel(40, 24)
	m, _ = update(m, special(tea.KeyEnd))
	if m.scroll == 0 || hasAction(m.targets, "profiles.url") {
		t.Fatal("End should scroll the address field out of the viewport")
	}
	m, cmd := clickTarget(t, m, "profiles.update-all")
	if !m.busy || cmd == nil || hasAction(m.targets, "profiles.url") || len(m.notification.Items) != 1 {
		t.Fatal("the header should start Update all from the scrolled page")
	}
	t.Cleanup(m.cancel)
	m.notification.Items[0].ShowAfter = time.Time{}
	m.layout()
	if len(m.notification.Overlays) != 1 {
		t.Fatal("expected the active update to show one progress card")
	}
	card := m.notification.Overlays[0]
	rows := strings.Split(ansi.Strip(card.Content), "\n")
	if len(rows) != 4 || strings.TrimSpace(rows[0]+rows[len(rows)-1]) != "" ||
		!hasAction(card.Targets, "notification.cancel.1") || !hasAction(card.Targets, "notification.close.1") {
		t.Fatalf("missing padding or actions on the scrolled progress card:\n%s", strings.Join(rows, "\n"))
	}
	g := dashboardGeometry(m.dashboardOptions())
	header := ansi.Strip(strings.Split(m.screen, "\n")[g.HeaderY])
	if !strings.Contains(header, pageTitle("profiles", m.locale)) {
		t.Fatalf("the progress card covered the page title: %q", header)
	}
}
