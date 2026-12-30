package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func TestProfileChecksAreIndependentByID(t *testing.T) {
	ids := []string{"slow", "second", "ready"}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "ready", Profiles: ids, ProfileDetails: profileFixtures(ids...)}}
	m := profileInteractionsModel(b, 120, 32)
	first := m.beginProfileValidation(ids[0])
	second := m.beginProfileValidation(ids[1])
	defer m.cancelProfileCheck("slow")
	defer m.cancelProfileCheck("second")
	if hint := m.profilesContextHelp(); strings.Count(hint, "Esc") != 1 || !strings.Contains(hint, "Esc Cancel validation") {
		t.Fatalf("Esc must only offer to cancel the focused check: %q", hint)
	}
	if m.busy || m.beginProfileValidation("slow") != nil || !m.pageHeader().enabled("profiles.update-all") {
		t.Fatal("background check claimed a foreground job or allowed a duplicate attempt")
	}
	p := download.Progress{Detail: "GeoSite.dat", Downloaded: 65536, Sample: true}
	m.profileChecks["slow"].progress = func() download.Progress { return p }
	m.profileChecks["second"].progress = func() download.Progress { return download.Progress{Detail: "GeoIP.dat"} }
	m.tickProfileChecks(profileCheckTick(m.profileCheckTick))
	m.profileChecks["slow"].changedAt = time.Now().Add(-12 * time.Second)
	card := func(i int) string { return ansi.Strip(strings.Join(m.profileView().Card(i, 44).Lines, "\n")) }
	if !strings.Contains(card(0), "Downloading GeoData · GeoSite.dat") || !strings.Contains(card(0), "Waiting ") ||
		!strings.Contains(card(1), "GeoIP.dat") || strings.Contains(card(1), "GeoSite.dat") || strings.Contains(card(2), "Downloading") {
		t.Fatalf("incorrect card progress:\n%s\n%s\n%s", card(0), card(1), card(2))
	}
	for _, id := range []string{"profile.0", "profiles.menu.0", "profiles.validate.0", "profiles.apply.0", "profiles.refresh.0", "profiles.delete.0"} {
		if handled, cmd := m.profileAction(id); !handled || cmd != nil || m.busy || m.menu.IsOpen() || m.form != "" {
			t.Fatalf("action %q was allowed during validation", id)
		}
	}
	if handled, cmd := m.profileCardClick("profile.0"); !handled || cmd != nil || m.busy {
		t.Fatal("a click activated a checking card")
	}
	m.openProfileMenu(0, 10, 10)
	if m.menu.IsOpen() {
		t.Fatal("right-click opened a checking card's menu")
	}
	m.openProfileDelete("ready")
	if choices := m.profileReplacementSelect().Items; len(choices) != 1 || choices[0].ID != "default" {
		t.Fatal("checking card offered as a deletion replacement")
	}
	m.closeProfileForm()
	b.snapshot.Profiles = []string{"ready", "second", "slow"}
	m, _ = update(m, coreStatusMsg{generation: m.statusGeneration, snapshot: b.snapshot})
	if !hasAction(m.targets, "profiles.menu.0") || hasAction(m.targets, "profiles.refresh.2") || hasAction(m.targets, "profiles.menu.2") ||
		!hasAction(m.targets, profiles.CancelValidationPrefix+"2") || !strings.Contains(card(2), "GeoSite.dat") {
		t.Fatal("reordering lost the identity of a checking card", ansi.Strip(m.screen))
	}
	m, _ = clickTarget(t, m, profiles.CancelValidationPrefix+"2")
	if !errors.Is(m.profileChecks["slow"].ctx.Err(), context.Canceled) || m.profileChecks["second"].ctx.Err() != nil || m.busy {
		t.Fatal("cancel did not address exactly one job")
	}
	m = finishProfileJob(t, m, first)
	if m.checkingProfile("slow") || !m.checkingProfile("second") {
		t.Fatal("canceled card remained locked or released its neighbor")
	}
	m.focus = "profile.1"
	m, _ = update(m, special(tea.KeyEscape))
	if !errors.Is(m.profileChecks["second"].ctx.Err(), context.Canceled) {
		t.Fatal("Escape did not cancel the focused card")
	}
	m = finishProfileJob(t, m, second)
	if len(m.profileChecks) != 0 || m.tickProfileChecks(profileCheckTick(m.profileCheckTick)) != nil {
		t.Fatal("validation did not retire its timer")
	}
}

func TestDelayedCheckDoesNotRollBackSelectionOrInterruptAnEditor(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "before", Profiles: []string{"slow", "before"}, ProfileDetails: profileFixtures("slow", "before")}}
	m := profileInteractionsModel(b, 120, 32)
	stale := profileJobMessage(t, m.beginProfileValidation("slow"))
	b.snapshot = app.Snapshot{Installed: true, Applied: "new", Profiles: []string{"new", "slow", "before"}, ProfileDetails: profileFixtures("new", "slow", "before")}
	b.getProfileSettings = func(_ context.Context, id string) (app.ProfileSettings, error) {
		return app.ProfileSettings{ID: id, Name: "New", Address: "/tmp/profile"}, nil
	}
	m = finishProfileJob(t, m, m.applyProfile("new"))
	m = openSettingsForTest(t, m, "new")
	m.profileDialogs.fields.description.SetValue("unsaved changes")
	focus, op := m.focus, m.notification.operation
	m, _ = update(m, stale)
	if m.snapshot.Applied != "new" || !slices.Equal(m.snapshot.Profiles, b.snapshot.Profiles) || m.form != "profile-settings" ||
		m.profileDialogs.fields.description.Value() != "unsaved changes" || m.focus != focus || m.notification.operation != op {
		t.Fatal("late validation changed the foreground editor, selection or library")
	}
	checks := len(m.notification.Items)
	m, _ = update(m, stale)
	if len(m.notification.Items) != checks {
		t.Fatal("a stale completion published twice")
	}
}

func delayedFirstImport(t *testing.T) (Model, *profileClickBackend, profileCheckDone) {
	t.Helper()
	b := &profileClickBackend{fakeBackend: &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "default"}}}
	b.snapshot.Service.State = "inactive"
	b.saveProfile = func(_ context.Context, draft app.ProfileDraft) (app.ProfileSaveResult, error) {
		name := strings.TrimPrefix(draft.Address, "https://example.invalid/")
		info := app.ProfileInfo{ID: name, Name: name}
		position := len(b.snapshot.Profiles)
		b.snapshot.Profiles = append(b.snapshot.Profiles, info.ID)
		b.snapshot.ProfileDetails = append(b.snapshot.ProfileDetails, info)
		return app.ProfileSaveResult{ProfileInfo: info, Position: position, AutoActivate: position == 0}, nil
	}
	b.completeImport = func(_ context.Context, saved app.ProfileSaveResult) error {
		if saved.AutoActivate {
			b.snapshot.Applied = saved.ID
		}
		return nil
	}
	m := profileInteractionsModel(b.fakeBackend, 160, 40)
	m.backend, m.locale = b, i18n.New(i18n.Chinese)
	submit := func(name string) tea.Cmd {
		t.Helper()
		m.activate("profiles.url")
		m, _ = update(m, paste("https://example.invalid/"+name))
		var cmd tea.Cmd
		m, cmd = update(m, special(tea.KeyEnter))
		m, cmd = update(m, profileJobResult(t, cmd))
		return cmd
	}
	first := submit("Alpha")
	second := submit("Beta")
	// The first import selected Alpha and read it back, but its message
	// hasn't reached Update. The second card is now free to select.
	late := profileJobMessage(t, first).(profileCheckDone)
	m = finishProfileJob(t, m, second)
	if late.snapshot.Applied != "Alpha" || m.snapshot.Applied != "Alpha" || !m.checkingProfile("Alpha") {
		t.Fatal("expected the first selection with only its completion still pending")
	}
	return m, b, late
}

func TestDelayedFirstImportAfterManualSelection(t *testing.T) {
	for _, state := range []string{"selected", "switching", "read failed"} {
		t.Run(state, func(t *testing.T) {
			m, b, late := delayedFirstImport(t)
			defer m.stopRuntime()
			m, cmd := clickTarget(t, m, "profile.1")
			op := m.notification.operation.ID
			if state == "read failed" {
				b.snapshotErr = errors.New("state unavailable")
			}
			if state != "switching" {
				m = finishProfileJob(t, m, cmd)
			}
			m, _ = update(m, late)
			want := m.tr("profiles.imported", "Alpha")
			i := m.notification.Index(late.check.operation.ID, "")
			if i < 0 || m.notification.Items[i].Kind != "done" || m.notification.Items[i].Message != want {
				t.Fatalf("expected only %q for the delayed import", want)
			}
			if state == "read failed" {
				i := m.notification.Index(op, "")
				if !m.snapshotStale || i < 0 || m.notification.Items[i].Kind != "error" {
					t.Fatal("late import hid the failed selection readback")
				}
				return
			}
			if state == "switching" {
				m = finishProfileJob(t, m, cmd)
			}
			if m.snapshot.Applied != "Beta" || !slices.Equal(b.calls, []string{"Beta"}) {
				t.Fatal("late check changed the manual selection")
			}
			screen := ansi.Strip(m.View().Content)
			if !strings.Contains(screen, want) || !strings.Contains(screen, m.tr("feedback.selected", "Beta")) ||
				strings.Contains(screen, m.tr("feedback.next_start")) {
				t.Fatal("the visible notices conflict with the current selection")
			}
		})
	}
}

func TestDelayedFirstImportUsesLatestCoreState(t *testing.T) {
	for _, state := range []string{"inactive", "active", "unconfirmed"} {
		t.Run(state, func(t *testing.T) {
			m, b, late := delayedFirstImport(t)
			defer m.stopRuntime()
			kind, want := "done", m.tr("profiles.imported_selected", "Alpha")
			switch state {
			case "inactive":
				want += "\n" + m.tr("feedback.next_start")
			case "active":
				b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
			case "unconfirmed":
				b.snapshot.ServiceError = "service unavailable"
				kind, want = "error", m.tr("feedback.runtime_unconfirmed", m.tr("profiles.imported", "Alpha"))
			}
			read := m.refreshCoreStatus()
			m, _ = update(m, read(), late)
			i := m.notification.Index(late.check.operation.ID, "")
			if i < 0 || m.notification.Items[i].Kind != kind || m.notification.Items[i].Message != want {
				t.Fatalf("expected %s %q for the delayed import", kind, want)
			}
		})
	}
}

func TestProfileCheckCompletesDuringAnotherSave(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{"slow"}, ProfileDetails: profileFixtures("slow")}}
	m := profileInteractionsModel(b, 120, 32)
	check := profileJobMessage(t, m.beginProfileValidation("slow"))
	m.openProfileCreate()
	m.profileDialogs.fields.source.SetValue("/tmp/pending.yaml")
	save := m.submitProfileCreate()
	op, id, ctx := m.notification.operation, m.id, m.opCtx
	m, _ = update(m, check)
	if !m.busy || m.form != "profile-create" || m.profileDialogs.fields.source.Value() != "/tmp/pending.yaml" ||
		m.notification.operation != op || ctx.Err() != nil || m.id != id || !m.profileRefreshPending {
		t.Fatal("background result consumed a foreground save")
	}
	m, _ = update(m, profileJobResult(t, save))
	if m.busy || m.form != "" || len(m.profileChecks) != 1 {
		t.Fatal("foreground save did not hand off to an independent check")
	}
	for _, job := range m.profileChecks {
		job.cancel()
	}
}

func TestCancelSavedCardBeforePublicationIsInformational(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "First"}, AutoActivate: true}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{"first"}, ProfileDetails: []app.ProfileInfo{saved.ProfileInfo}}}
	b.completeImport = func(ctx context.Context, _ app.ProfileSaveResult) error { return ctx.Err() }
	m := profileInteractionsModel(b, 120, 32)
	cmd := m.finishProfileSave(saved, false)
	m.cancelProfileCheck(saved.ID)
	m = finishProfileJob(t, m, cmd)
	want := m.tr("feedback.profile_created", "First") + "\n" + m.tr("profiles.validation_canceled")
	if len(m.notification.Items) != 1 || m.notification.Items[0].Message != want ||
		m.notification.Items[0].Kind != "info" || m.notification.Items[0].Critical {
		t.Fatalf("expected one cancellation notice: %+v", m.notification.Items)
	}
}

func TestSupersededFirstSelectionIsASuccessfulInactiveImport(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "First"}, AutoActivate: true}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "chosen", Profiles: []string{"first", "chosen"}, ProfileDetails: profileFixtures("first", "chosen")}}
	b.completeImport = func(context.Context, app.ProfileSaveResult) error { return app.ErrProfileAutoSelectionSkipped }
	m := profileInteractionsModel(b, 120, 32)
	cmd := m.finishProfileSave(saved, false)
	m = finishProfileJob(t, m, cmd)
	if m.snapshot.Applied != "chosen" || len(m.notification.Items) != 1 || m.notification.Items[0].Message != m.tr("profiles.imported", "First") ||
		m.notification.Items[0].Kind != "done" {
		t.Fatalf("manual selection did not take priority: %+v", m.notification.Items)
	}
}

func TestSlowSourceShowsProgressOnlyInTheExistingHint(t *testing.T) {
	m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}}, 120, 32)
	m.profilesUI.URL.SetValue("https://example.invalid/hidden?token=private")
	m.beginProfileURLImport()
	defer m.cancel()
	p := profile.SourceProgress{Started: time.Now(), Attempt: 1}
	m.profileDialogs.sourceProgress = func() profile.SourceProgress { return p }
	if got := m.profileImportHelp(); got != m.tr("profiles.import_cancel_keys") {
		t.Fatalf("an instant import added extra text: %q", got)
	}
	p.Started = p.Started.Add(-3 * time.Second)
	p.Received, p.Total = 65536, 131072
	for _, label := range []string{"Downloading subscription", "Retrying via Mihomo"} {
		hint := m.profileImportHelp()
		if !strings.Contains(hint, label) || !strings.Contains(hint, "64.0 KiB / 128.0 KiB") ||
			!strings.HasPrefix(hint, m.tr("profiles.import_cancel_keys")) || strings.Contains(hint, "private") {
			t.Fatalf("missing or sensitive import hint: %q", hint)
		}
		p.Attempt++
	}
	m.cancelTask(false)
	if m.profileImportHelp() != m.tr("profiles.import_cancel_keys") {
		t.Fatal("source progress leaked after cancellation")
	}
}

func TestProfileChecksCannotOutliveExit(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	started := make(chan struct{})
	b.validateSaved = func(ctx context.Context, id string) error {
		if id != "running" {
			t.Errorf("a queued task started after exit")
			return nil
		}
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	m := ready(b)
	cmd := m.beginProfileValidation("running")
	queued := m.beginProfileValidation("queued")
	work := cmd().(tea.BatchMsg)[0]
	done := make(chan struct{})
	go func() { work(); close(done) }()
	<-started
	if m.requestQuit() == nil {
		t.Fatal("quit was blocked by background downloads")
	}
	m.waitForProfileChecks()
	queued()
	<-done
}

func TestSavedProfileKeepsPlaceThroughValidation(t *testing.T) {
	for _, tt := range []struct {
		name     string
		position int
		order    []string
	}{
		{"first", 0, []string{"new", "old"}},
		{"last", 1, []string{"old", "new"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "old", Profiles: []string{"old"}, ProfileDetails: profileFixtures("old")}}
			m := profileInteractionsModel(b, 160, 40)
			saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "new", Name: "new"}, Position: tt.position}
			check := m.finishProfileSave(saved, false)
			defer m.cancelProfileCheck("new")
			m.layout()
			if !slices.Equal(m.snapshot.Profiles, tt.order) || m.snapshot.ProfileDetails[tt.position].ID != "new" {
				t.Fatalf("pending cards = %v, want %v", m.snapshot.Profiles, tt.order)
			}
			// Start moving horizontally while the new card is still checking.
			m, _ = update(m, key("a"), special(tea.KeyEscape), special(tea.KeyDown), special(tea.KeyRight))
			if m.focus != "profile.1" || (m.focusedProfileCheck() == "new") != (tt.position == 1) {
				t.Fatalf("pending focus = %q, checking %q", m.focus, m.focusedProfileCheck())
			}
			b.snapshot.Profiles, b.snapshot.ProfileDetails = tt.order, profileFixtures(tt.order...)
			m = finishProfileJob(t, m, check)
			m, _ = update(m, special(tea.KeyEnter))
			if m.form != "profile-settings" || m.name != tt.order[1] {
				t.Fatalf("Enter opened %q for %q, want settings for %q", m.form, m.name, tt.order[1])
			}
			m.cancel()
		})
	}
}
