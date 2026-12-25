package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
)

func TestOverviewServiceProgressBecomesReadableResult(t *testing.T) {
	for _, active := range []bool{false, true} {
		m, _ := coreToggleTestModel(t, active)
		defer m.stopRuntime()
		m.activate("core.toggle")
		m.syncNotification()
		progress := &m.notification.Items[0]
		progress.ShowAfter = time.Time{}
		m.layout()
		if len(m.notification.Overlays) != 1 || coreSwitchPhase(m.dashboardOptions()) != "pending" {
			t.Fatal("slow operation lost its cancellable progress")
		}
		id := progress.ID
		s := m.snapshot
		s.Service = service.Status{State: "active", Active: true}
		if active {
			s.Service = service.Status{State: "inactive"}
		}
		m, _ = update(m, resultMsg{id: m.id, success: "Finished", actionSucceeded: true, hasSnapshot: true, snapshot: s})
		item := noticeByID(t, m, id)
		if item.Kind != "done" || item.Silent || item.Remaining != 3*time.Second || item.Started.IsZero() || len(m.notification.Overlays) != 1 {
			t.Fatalf("visible progress disappeared without a timed result: %+v", item)
		}
	}
}

func TestStartLimitExplainsOnlyRejectedServiceCommands(t *testing.T) {
	m, b := coreToggleTestModel(t, false)
	defer m.stopRuntime()
	b.snapshot.Capabilities.Backend = service.SystemdBackend
	b.snapshot.Service = service.Status{State: "failed", Result: "start-limit-hit"}
	m.snapshot = b.snapshot
	if !strings.Contains(m.contextHelp(), m.tr("dashboard.core.retry")) {
		t.Fatal("failed core did not offer retry")
	}
	for _, tc := range []struct {
		err       error
		want      string
		remaining time.Duration
	}{
		{diag.New("diagnostic.service.control", "%s service %s: %w", "start", "fixture.service", errors.New("exit status 1")), m.tr("dashboard.core.startLimit"), 8 * time.Second},
		{errors.New("port conflict"), "port conflict", 0},
	} {
		b.control = func(context.Context, string) error { return tc.err }
		cmd := m.activate("core.toggle")
		m, _ = update(m, actionCmd(t, cmd)())
		if len(m.notification.Items) != 1 || len(notificationLayout(m.dashboardOptions())) != 1 {
			t.Fatal("retry must update one visible error")
		}
		item := m.notification.Items[0]
		if item.Kind != "error" || item.Message != tc.want || item.Details != m.locale.Error(tc.err) || item.Remaining != tc.remaining {
			t.Fatalf("unexpected retry error: %+v", item)
		}
	}
}

func TestRoutineSuccessIsQuietButFailuresStillShowImmediately(t *testing.T) {
	m := noticeModel()
	m.begin("Saving theme", "Theme saved", func(context.Context) error { return nil }, notificationOperation{Key: "theme", Context: "Theme"})
	m.syncNotification()
	if len(notificationLayout(m.dashboardOptions())) != 0 {
		t.Fatal("a fast operation flashed a progress toast")
	}
	m, _ = update(m, resultMsg{id: m.id, success: "Theme saved", hasSnapshot: true, snapshot: m.snapshot})
	if len(notificationLayout(m.dashboardOptions())) != 0 || len(m.notification.Items) != 1 || !m.notification.Items[0].Silent {
		t.Fatal("routine success covered the page instead of remaining quiet")
	}
	item := m.notification.Items[0]
	if item.Started.IsZero() {
		t.Fatal("quiet success has no expiry and would accumulate indefinitely")
	}
	m.expireNotification(notice.Expired{ID: item.ID, Generation: item.Generation})
	if len(m.notification.Items) != 0 {
		t.Fatal("quiet success did not expire")
	}
	m.begin("Saving theme", "Theme saved", func(context.Context) error { return nil }, notificationOperation{Key: "theme", Context: "Theme"})
	m.syncNotification()
	m, _ = update(m, resultMsg{id: m.id, err: errors.New("fixture apply failed"), hasSnapshot: true, snapshot: m.snapshot})
	if len(notificationLayout(m.dashboardOptions())) == 0 || m.notification.Items[0].Kind != "error" || m.notification.Items[0].Silent {
		t.Fatal("failure was hidden by the quiet-success policy")
	}
}

func TestLongOperationsRevealProgressWithoutResettingDelay(t *testing.T) {
	m := noticeModel()
	m.begin("Downloading profile", "Profile saved", func(context.Context) error { return nil }, notificationOperation{Key: "profile.refresh:work", Context: "Work profile"})
	m.syncNotification()
	deadline := m.notification.Items[0].ShowAfter
	o := m.dashboardOptions()
	o.Now = deadline.Add(-time.Nanosecond)
	if len(notificationLayout(o)) != 0 {
		t.Fatal("progress appeared before its delay")
	}
	m.message = "Still downloading profile"
	m.syncNotification()
	if m.notification.Items[0].ShowAfter != deadline {
		t.Fatal("a progress update restarted the toast delay")
	}
	o = m.dashboardOptions()
	o.Now = deadline
	if len(notificationLayout(o)) == 0 {
		t.Fatal("long operation lost its progress and cancellation feedback")
	}
}

func TestQuietInformationDoesNotHideAttentionNotifications(t *testing.T) {
	m := noticeModel()
	failed := publishNotice(&m, "service.start", "error", "Start failed")
	m.prepareNotification("profile.cancel", "Cancel")
	m.failure, m.message, m.messageInformational = "", "Cancelled", true
	m.syncNotification()
	layers := notificationLayout(m.dashboardOptions())
	if len(layers) != 1 || len(layers[0].IDs) != 1 || layers[0].IDs[0] != failed {
		t.Fatal("ordinary information displaced the actionable error or added overflow")
	}
	m.prepareNotification("attention", "Action required")
	m.notification.critical = true
	m.message = "Manual follow-up required"
	m.syncNotification()
	if m.notification.Items[len(m.notification.Items)-1].Silent {
		t.Fatal("explicitly important information was suppressed")
	}
}

func TestNotificationSuccessDeliveryFollowsOperationAndVisibleResult(t *testing.T) {
	for _, tc := range []struct {
		key, origin, page string
		popup             bool
	}{
		{"profile.apply:work", "profiles", "profiles", true},
		{"profile.add:work", "profiles", "overview", true},
		{"profile.create:work", "profiles", "profiles", true},
		{"profile.delete:work", "profiles", "profiles", true},
		{"profile.refresh:work", "profiles", "profiles", true},
		{"profile.refresh-all", "profiles", "profiles", true},
		{"service.restart", "overview", "overview", true},
		{"terminal-proxy", "overview", "overview", false},
		{"terminal-proxy", "overview", "settings", true},
		{"service.start", "overview", "overview", false},
		{"service.stop", "overview", "settings", true},
		{"tun", "overview", "overview", false},
		{"tun", "overview", "settings", true},
		{"install", "overview", "settings", true},
		{"node.select:group", "proxies", "proxies", false},
		{"mode.direct", "overview", "overview", false},
		{"connections.close-all", "connections", "connections", false},
		{"check-update", "overview", "settings", false},
	} {
		t.Run(tc.key+"/"+tc.page, func(t *testing.T) {
			m := noticeModel()
			m.page = tc.origin
			m.snapshot.Installed = true
			m.wizard.Inline = false
			m.begin("Working", "Finished", func(context.Context) error { return nil }, notificationOperation{Key: tc.key})
			m.syncNotification()
			if len(m.notification.Items) != 1 {
				t.Fatalf("expected one in-flight operation, got %+v", m.notification.Items)
			}
			progress := m.notification.Items[0]
			m.page = tc.page
			m, _ = update(m, resultMsg{id: m.id, success: "Finished", snapshot: m.snapshot, hasSnapshot: true})
			if len(m.notification.Items) != 1 {
				t.Fatalf("expected one result for %s, got %+v", tc.key, m.notification.Items)
			}
			item := m.notification.Items[0]
			if item.ID != progress.ID || item.Kind != "done" || item.Silent == tc.popup || item.Remaining != 3*time.Second {
				t.Fatalf("unexpected result for %s on %s: %+v", tc.key, tc.page, item)
			}
		})
	}
}

func TestControlNotificationReportsUnconfirmedModeAndShellActivation(t *testing.T) {
	m := noticeModel()
	m.begin("Changing mode", "Mode saved", func(context.Context) error { return nil }, notificationOperation{Key: "mode.direct"})
	snapshot := m.snapshot
	snapshot.Service.Active = true
	snapshot.Mode.Desired, snapshot.Mode.Actual = "direct", "rule"
	m, _ = update(m, resultMsg{id: m.id, success: "Mode saved", snapshot: snapshot, actionSucceeded: true, hasSnapshot: true})
	item := m.notification.Items[0]
	if item.Kind != "warning" || item.Silent || item.Message != m.tr("notification.modeUnconfirmed") || item.Remaining != 0 {
		t.Fatalf("unconfirmed mode: %+v", item)
	}
	m.begin("Updating shell", "Saved", func(context.Context) error { return nil }, notificationOperation{Key: "terminal-proxy"})
	snapshot.TerminalProxy.State = "pending"
	snapshot.TerminalProxy.Pending = true
	snapshot.TerminalProxy.ActivationCommand = "source private-path"
	m, _ = update(m, resultMsg{id: m.id, success: "Saved", snapshot: snapshot, actionSucceeded: true, hasSnapshot: true})
	item = m.notification.Items[len(m.notification.Items)-1]
	if item.Kind != "warning" || item.Silent || item.Message != m.tr("terminal.savedActivation") || !item.Started.IsZero() {
		t.Fatalf("pending shell activation: %+v", item)
	}
}

func TestNotificationExpiryKeepsTheSavedProfileDiagnosis(t *testing.T) {
	m, b := profileClickModel(t, true, false, false, false)
	info := &b.snapshot.ProfileDetails[1]
	info.Validated = false
	info.ValidationFailure = profile.ValidationFailure{Code: "diagnostic.config.geoHTTP", Field: "GeoSite.dat", Entry: 503}
	b.err = diag.New("diagnostic.profile.validate", "profile %s failed core validation", info.ID)
	m = finishProfileJob(t, m, m.applyProfile(info.ID))
	item := m.notification.Items[0]
	if item.Kind != "error" || item.Remaining != 8*time.Second || item.Started.IsZero() {
		t.Fatalf("expected a timed selection failure: %+v", item)
	}
	m, _ = update(m, notice.Expired{ID: item.ID, Generation: item.Generation})
	if len(m.notification.Items) != 0 || !strings.Contains(ansi.Strip(m.screen), "HTTP 503") || !m.targetVisible("profiles.validate.0") {
		t.Fatal("expiry lost the saved failure or its retry action")
	}

	// A previous diagnostic on the same card cannot explain a new failure.
	b.err = errors.New("could not open the subscription")
	m = finishProfileJob(t, m, m.applyProfile(info.ID))
	item = m.notification.Items[0]
	if item.Critical || item.Remaining != 0 || !item.Started.IsZero() || !strings.Contains(item.Message, b.err.Error()) {
		t.Fatalf("the only copy of a failure must remain available: %+v", item)
	}
}

func TestNotificationInitialReadErrorExpiresOnlyWithAnIndependentDiagnosis(t *testing.T) {
	for _, joined := range []bool{false, true} {
		b := &fakeBackend{snapshotErr: errors.New("library unavailable")}
		if joined {
			b.prefsErr = errors.New("preference read failed")
		}
		m := newTestModel(t.Context(), b, "en")
		m, _ = update(m, m.snapshotCmd(m.id, m.opCtx, true)(), tea.WindowSizeMsg{Width: 120, Height: 32})
		item := m.notification.Items[0]
		if joined {
			if item.Remaining != 0 || !item.Started.IsZero() {
				t.Fatal("the empty state cannot show the additional preference error")
			}
			continue
		}
		if item.Remaining != 8*time.Second || item.Started.IsZero() {
			t.Fatalf("initial diagnosis did not start its timer: %+v", item)
		}
		m, _ = update(m, notice.Expired{ID: item.ID, Generation: item.Generation}, key("2"))
		if len(m.notification.Items) != 0 || !strings.Contains(ansi.Strip(m.screen), b.snapshotErr.Error()) {
			t.Fatal("the original read error must remain on the page after expiry")
		}
	}
}

func TestNotificationDelayControllerErrorHasNoOtherDiagnosis(t *testing.T) {
	m := noticeModel()
	m.reportProxyDelayError(errors.New("controller unavailable"))
	m, _ = update(m, tea.KeyReleaseMsg{})
	item := m.notification.Items[0]
	if item.Kind != "error" || item.Remaining != 0 || !item.Started.IsZero() {
		t.Fatalf("a controller error is not a timed latency summary: %+v", item)
	}
}

func TestBackgroundInstallNotificationLeavesTheProblemOnOverview(t *testing.T) {
	m := noticeModel()
	m, _ = activateWizard(m, "install")
	m, _ = update(m, key("7"))
	m, _ = update(m, wizardMsg{id: m.id, kind: m.job, err: errors.New("release lookup failed")})
	item := m.notification.Items[0]
	if item.Kind != "error" || item.Remaining != 8*time.Second || item.Started.IsZero() {
		t.Fatalf("expected a timed background installation error: %+v", item)
	}
	problem := m.wizard.Problem
	// The overview hides the toast while its own card describes the error.
	m.notification.Items[0].Started = time.Now().Add(-2 * time.Second)
	m, _ = update(m, key("1"))
	hidden := noticeByID(t, m, item.ID)
	if !hidden.Started.IsZero() || hidden.Remaining <= 0 || hidden.Remaining > 6*time.Second {
		t.Fatalf("returning to the setup card reset the timer: %+v", hidden)
	}
	m, _ = update(m, key("7"))
	item = noticeByID(t, m, item.ID)
	if item.Started.IsZero() || item.Remaining != hidden.Remaining {
		t.Fatalf("leaving overview should resume the remaining time: %+v", item)
	}
	m, _ = update(m, notice.Expired{ID: item.ID, Generation: item.Generation}, key("1"))
	if len(m.notification.Items) != 0 || problem == "" || !strings.Contains(ansi.Strip(m.screen), problem) {
		t.Fatal("returning to overview after expiry should still explain the installation failure")
	}
}

func TestNotificationFocusAndHoverPauseDifferentCards(t *testing.T) {
	m := noticeModel()
	m.prepareNotification("website-editor", "Site")
	m.message, m.messageTransient, m.notification.warning = "Site changed", false, true
	m.syncNotification()
	m.prepareNotification("service.start", "Start")
	m.failure, m.notification.reasonOnPage = "Restart limit reached", true
	m.syncNotification()
	m.layout()
	m.syncNotificationTimers(time.Now())
	if len(m.notification.Items) != 2 {
		t.Fatalf("expected two cards, got %+v", m.notification.Items)
	}
	warning, failure := m.notification.Items[0], m.notification.Items[1]
	if warning.Started.IsZero() || failure.Started.IsZero() {
		t.Fatal("both notifications should be timing before interaction")
	}
	m.focus = noticeCloseID(failure.ID)
	closeWarning := noticeTarget(t, m, noticeCloseID(warning.ID))
	m, _ = update(m, tea.MouseMotionMsg{X: closeWarning.X, Y: closeWarning.Y})
	for _, item := range []notice.Item{warning, failure} {
		if !noticeByID(t, m, item.ID).Started.IsZero() {
			t.Fatalf("timer kept running on the %s being read", item.Kind)
		}
		m, _ = update(m, notice.Expired{ID: item.ID, Generation: item.Generation})
	}
	m, _ = update(m, tea.MouseMotionMsg{X: 0, Y: 0})
	if noticeByID(t, m, warning.ID).Started.IsZero() || !noticeByID(t, m, failure.ID).Started.IsZero() {
		t.Fatal("moving the pointer away should resume only the warning")
	}
}

func TestTerminalProxyUndoNotificationKeepsConfirmedState(t *testing.T) {
	m := noticeModel()
	m.begin("Updating shell", "Saved", func(context.Context) error { return nil }, notificationOperation{Key: "terminal-proxy"})
	snapshot := m.snapshot
	snapshot.TerminalProxy.State = "disabling"
	snapshot.TerminalProxy.RevisionOnly = true
	m, _ = update(m, resultMsg{id: m.id, success: "Off after exit", snapshot: snapshot, actionSucceeded: true, hasSnapshot: true})
	item := m.notification.Items[0]
	if item.Kind != "done" || item.Message != m.tr("terminal.unchanged") {
		t.Fatalf("undo announced another switch: %+v", item)
	}
}

func TestModeNotificationConfirmsSavedChoiceAndRunningMode(t *testing.T) {
	for _, tc := range []struct {
		name            string
		active          bool
		desired, actual string
		warn            bool
	}{
		{"stopped", false, "direct", "", false},
		{"running", true, "direct", "direct", false},
		{"choice not saved", true, "rule", "rule", true},
		{"running mode differs", true, "direct", "global", true},
		{"missing mode", false, "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := noticeModel()
			m.begin("Changing mode", "Mode saved", func(context.Context) error { return nil }, notificationOperation{Key: "mode.direct"})
			s := m.snapshot
			s.Service.Active = tc.active
			s.Mode.Desired, s.Mode.Actual = tc.desired, tc.actual
			m, _ = update(m, resultMsg{id: m.id, success: "Mode saved", snapshot: s, actionSucceeded: true, hasSnapshot: true})
			item := m.notification.Items[0]
			if tc.warn {
				if item.Kind != "warning" || item.Message != m.tr("notification.modeUnconfirmed") || item.Silent {
					t.Fatalf("expected visible warning, got %+v", item)
				}
			} else if item.Kind != "done" || !item.Silent {
				t.Fatalf("expected confirmed mode, got %+v", item)
			}
		})
	}
}
