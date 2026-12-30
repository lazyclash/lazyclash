package tui

import (
	"context"
	"errors"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

// The pointer also identifies this attempt. An old completion must never
// finish a retry, even if the card has since moved to another grid position.
type profileCheck struct {
	id         string
	generation uint64
	foreground uint64
	operation  notificationOperation
	ctx        context.Context
	cancel     context.CancelFunc
	progress   func() download.Progress
	run        sync.Once
	last       download.Progress
	changedAt  time.Time
}

type profileCheckDone struct {
	check *profileCheck
	resultMsg
}

type profileCheckTick uint64

func (m *Model) startProfileCheck(id string, saved *app.ProfileSaveResult, op notificationOperation) tea.Cmd {
	if m.busy || m.quitting || m.profileChecks[id] != nil {
		return nil
	}
	if saved == nil {
		// The card now shows live progress for this retry.
		m.resolveNotificationIssue(op.Key)
	}
	if m.profileChecks == nil {
		m.profileChecks = make(map[string]*profileCheck)
	}
	if op.ID == 0 {
		m.notification.nextOperation++
		op.ID, op.Page = m.notification.nextOperation, m.page
	}
	ctx, cancel := context.WithCancel(m.ctx)
	ctx, progress := mihomo.TrackValidation(ctx)
	check := &profileCheck{
		id: id, operation: op, generation: m.statusGeneration, foreground: m.id,
		ctx: ctx, cancel: cancel, progress: progress,
	}
	m.profileChecks[id] = check
	parent, backend, previous := m.ctx, m.backend, m.snapshot.Applied
	snapshot := m.dashboardSnapshot()
	work := func() tea.Msg {
		result := resultMsg{completedImport: saved, previousProfile: previous}
		check.run.Do(func() {
			if saved != nil {
				result.err = backend.CompleteProfileImport(ctx, *saved)
			} else {
				result.err = backend.ValidateSavedProfile(ctx, id)
			}
			result.actionSucceeded = result.err == nil
			// A single card can be canceled after the commit. Still observe the
			// outcome, but do not keep the application alive when it exits.
			read, stop := context.WithTimeout(parent, stateRefreshTimeout)
			defer stop()
			result.snapshot, result.snapshotErr = snapshot(read)
			result.hasSnapshot = result.snapshotErr == nil
		})
		return profileCheckDone{check: check, resultMsg: result}
	}
	if len(m.profileChecks) == 1 {
		m.profileCheckTick++
		return tea.Batch(work, nextProfileCheckTick(m.profileCheckTick))
	}
	return work
}

func nextProfileCheckTick(generation uint64) tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return profileCheckTick(generation) })
}

func (m *Model) tickProfileChecks(tick profileCheckTick) tea.Cmd {
	if uint64(tick) != m.profileCheckTick || len(m.profileChecks) == 0 || m.quitting {
		return nil
	}
	now := time.Now()
	redraw := false
	for _, check := range m.profileChecks {
		p := check.progress()
		if p.Detail != check.last.Detail || p.Downloaded != check.last.Downloaded {
			check.changedAt = now
		}
		if p != check.last || p.Detail != "" && now.Sub(check.changedAt) >= 10*time.Second {
			check.last, redraw = p, true
		}
	}
	if redraw && m.page == "profiles" {
		m.renderLayout()
	}
	return nextProfileCheckTick(m.profileCheckTick)
}

func (m *Model) profileValidation(id string) profiles.Validation {
	if check := m.profileChecks[id]; check != nil {
		state := profiles.Validation{Active: true, Background: true, Canceling: check.ctx.Err() != nil}
		if !state.Canceling {
			state.Download = check.progress()
			if !check.changedAt.IsZero() && check.last.Detail == state.Download.Detail && check.last.Downloaded == state.Download.Downloaded {
				state.Idle = time.Since(check.changedAt)
			}
		}
		return state
	}
	if m.checkingProfile(id) {
		return profiles.Validation{Active: true, Download: m.validationDownload()}
	}
	return profiles.Validation{}
}

func (m *Model) focusedProfileCheck() string {
	_, index, ok := profiles.CardAction(m.focus)
	ids := profileview.IDs(m.snapshot.Profiles)
	if ok && index < len(ids) && m.profileChecks[ids[index]] != nil {
		return ids[index]
	}
	return ""
}

func (m *Model) cancelProfileCheck(id string) {
	if check := m.profileChecks[id]; check != nil {
		check.cancel()
	}
}

// The run context has already been canceled. Join running validators and
// prevent commands yet to be scheduled by Bubble Tea from starting on exit.
func (m *Model) waitForProfileChecks() {
	for _, check := range m.profileChecks {
		check.run.Do(func() {})
	}
}

// The first stopped heartbeat can start a background read before automatic
// selection commits. Its generation alone doesn't order the two reads. The
// app observes the selection and service under the same instance lock.
func (m *Model) newerFirstSelection(v profileCheckDone) bool {
	saved := v.completedImport
	return saved != nil && saved.AutoActivate && v.actionSucceeded && v.hasSnapshot &&
		v.snapshot.Applied == saved.ID && v.check.foreground == m.id &&
		m.snapshotReady && !m.listsStale() && m.snapshot.ServiceError == "" &&
		m.snapshot.Applied == v.previousProfile &&
		v.snapshot.ServiceObservedAt.After(m.snapshot.ServiceObservedAt)
}

func (m *Model) finishProfileCheck(v profileCheckDone) {
	check := v.check
	if m.profileChecks[check.id] != check {
		return
	}
	delete(m.profileChecks, check.id)
	check.cancel()
	if m.quitting {
		return
	}
	// Another job may have already saved, edited or selected a different
	// profile. Never replace its state with a potentially older full read.
	current := !m.busy && (check.generation == m.statusGeneration || m.newerFirstSelection(v))
	m.stopCoreStatus()
	if current && v.hasSnapshot {
		m.adoptSnapshot(v.snapshot)
	} else {
		if current && v.snapshotErr != nil && v.completedImport != nil && v.completedImport.AutoActivate {
			m.markOperationStateUnknown()
		}
		m.profileRefreshPending = true
	}

	op := check.operation
	if saved := v.completedImport; saved != nil {
		name := profile.DisplayName(saved.Name, saved.ID)
		if errors.Is(v.err, app.ErrProfileAutoSelectionSkipped) {
			op.Key = notificationKey("profile.validate", saved.ID)
			v.err, v.actionSucceeded = nil, true
		}
		if v.err == nil {
			v.success = m.tr("profiles.imported", name)
			// Only qualify a successful selection with the latest accepted
			// state. A conflicting readback still needs its original warning.
			if saved.AutoActivate && v.hasSnapshot && v.snapshot.Applied == saved.ID {
				v.snapshot = m.snapshot
				v.hasSnapshot = !m.busy && m.snapshotReady && !m.listsStale() && v.snapshot.Applied == saved.ID
			}
		}
	} else if v.err == nil {
		v.success = m.tr("profiles.validated", m.profileDisplayName(check.id))
	}
	if v.snapshotErr != nil {
		v.err = errors.Join(v.err, diag.New("diagnostic.refresh_state", "refresh current state: %w", v.snapshotErr))
	}
	// Reuse the normal localized result formatting without changing an
	// unrelated foreground job's notification, cancellation or input state.
	feedback := Model{locale: m.locale, page: m.page, notification: notificationState{operation: op}}
	feedback.actionFeedback(v.resultMsg)
	reason, onCard := m.profileCheckReason(v.resultMsg, check.id)
	feedback.notification.reasonOnPage = onCard
	item := feedback.notificationItem(feedback.notificationSource(), -1)
	// Another session can change the card's reason before readback. The
	// original validation still belongs to this card's next retry.
	validationKey := notificationKey("profile.validate", check.id)
	if saved := v.completedImport; item.Kind == "error" && saved != nil && saved.AutoActivate &&
		importValidationFailure(v.err, check.id) {
		item.Key = validationKey
	}
	if item.Kind == "error" && item.Key == validationKey && reason != "" {
		if saved := v.completedImport; saved != nil {
			item.Message = m.tr("profiles.import_validation_failed", profile.DisplayName(saved.Name, saved.ID))
		} else {
			item.Message = m.tr("profiles.retry_validation_failed", profileview.Name(&v.snapshot, check.id, m.locale))
		}
		item.StandaloneFailure, item.Details = true, reason
		if onCard {
			item.InlineProfileID = check.id
			item.InlineFallback = m.tr("profiles.validation_failed")
		}
	}
	m.notification.Publish(item, m.notification.Index(op.ID, item.Key))
}

// Only unwrap the first-import context. A separate failure to select,
// recover or save must stay visible when the user retries validation.
func importValidationFailure(err error, id string) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		d, ok := err.(*diag.Error)
		if !ok || d.Code == "diagnostic.profile.firstImportNotApplied" {
			continue
		}
		var joined interface{ Unwrap() []error }
		return (d.Code == "diagnostic.profile.build" || d.Code == "diagnostic.profile.validate") &&
			len(d.Args) > 0 && d.Args[0] == id && !errors.As(d, &joined) && !diag.RequiresAttention(d)
	}
	return false
}
