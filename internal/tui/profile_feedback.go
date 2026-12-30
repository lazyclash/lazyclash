package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
)

const savedProfileObservationKey = "profile.save-observation"

func (m *Model) profileDisplayName(id string) string {
	return profileview.Name(&m.snapshot, id, m.locale)
}

func (m *Model) importingProfile() bool {
	return m.busy && m.notification.operation.profileImport
}

// Keep short imports quiet. The existing hint row can explain a slow
// connection or a retry without moving any controls or adding a toast.
func (m *Model) profileImportHelp() string {
	hint := m.tr("profiles.import_cancel_keys")
	if m.profileDialogs.sourceProgress == nil || m.opCtx == nil || m.opCtx.Err() != nil {
		return hint
	}
	p := m.profileDialogs.sourceProgress()
	seconds := int(time.Since(p.Started).Seconds())
	if p.Started.IsZero() || p.Attempt == 1 && seconds < 2 {
		return hint
	}
	label := m.tr("profiles.source_wait", seconds)
	if p.Attempt > 1 {
		label = m.tr("profiles.source_retry", seconds)
	}
	if p.Received > 0 {
		label += " · " + termtext.Bytes(p.Received)
		if p.Total > 0 {
			label += " / " + termtext.Bytes(p.Total)
		}
	}
	return hint + " · " + label
}

func (m *Model) beginProfileImport(draft app.ProfileDraft, operation string) tea.Cmd {
	locale, backend := m.locale, m.backend
	title := m.tr("profiles.import_title")
	if operation == "profile.create" {
		title = m.tr("profiles.create_title")
	}
	key := notificationKey(operation, draft.Address)
	m.resolveNotificationIssue(key)
	return m.beginAction(m.tr("profiles.importing"), func(ctx context.Context) resultMsg {
		saved, err := backend.SaveProfile(ctx, draft)
		if err != nil {
			return resultMsg{err: err, keepSnapshot: saved.SourceRejected}
		}
		return resultMsg{savedProfile: &saved, success: locale.T("feedback.profile_created", profile.DisplayName(saved.Name, saved.ID))}
	}, notificationOperation{Key: key, Context: title, profileImport: true})
}

// Show the new card in its committed slot immediately. Otherwise the first
// validation result can move cards while the user is navigating the grid.
// A concurrent change from another session may have shortened the local list.
func (m *Model) finishProfileSave(saved app.ProfileSaveResult, canceled bool) tea.Cmd {
	if !slices.Contains(m.snapshot.Profiles, saved.ID) {
		ids := m.snapshot.Profiles
		m.snapshot.Profiles = slices.Insert(slices.Clip(ids), min(saved.Position, len(ids)), saved.ID)
	}
	index := slices.IndexFunc(m.snapshot.ProfileDetails, func(info app.ProfileInfo) bool { return info.ID == saved.ID })
	if index < 0 {
		details := m.snapshot.ProfileDetails
		m.snapshot.ProfileDetails = slices.Insert(slices.Clip(details), min(saved.Position, len(details)), saved.ProfileInfo)
	} else {
		m.snapshot.ProfileDetails = slices.Clone(m.snapshot.ProfileDetails)
		m.snapshot.ProfileDetails[index] = saved.ProfileInfo
	}
	unvalidated := m.snapshot.UnvalidatedProfiles
	index, found := slices.BinarySearch(unvalidated, saved.ID)
	if saved.Validated && found {
		m.snapshot.UnvalidatedProfiles = slices.Delete(slices.Clone(unvalidated), index, index+1)
	} else if !saved.Validated && !found {
		m.snapshot.UnvalidatedProfiles = slices.Insert(slices.Clone(unvalidated), index, saved.ID)
	}
	if m.quitting {
		return nil
	}
	if canceled {
		if saved.AutoActivate {
			m.message += "\n" + m.tr("profiles.activation_canceled")
		} else {
			m.message += "\n" + m.tr("profiles.validation_canceled")
		}
		// Reconcile the committed receipt before publishing the cancellation result.
		summary := m.message
		m.notification.operation.Key = savedProfileObservationKey
		return m.beginAction(m.tr("model.canceling"), func(context.Context) resultMsg {
			return resultMsg{success: summary}
		}, m.notification.operation)
	}
	// Transfer the original notification to the card. The foreground is
	// available for another import as soon as this receipt is visible.
	m.stopCoreStatus()
	m.message, m.failure = "", ""
	op := m.notification.operation
	op.Key = notificationKey("profile.validate", saved.ID)
	if saved.AutoActivate {
		op.Key = notificationKey("profile.apply", saved.ID)
	}
	return m.startProfileCheck(saved.ID, &saved, op)
}

func (m *Model) beginProfileValidation(id string) tea.Cmd {
	op := m.profileNotification("validate", m.tr("profiles.validation"), id)
	return m.startProfileCheck(id, nil, op)
}

func (m *Model) checkingProfile(id string) bool {
	op := m.notification.operation.Key
	return m.profileChecks[id] != nil || m.busy && op == notificationKey("profile.apply", id)
}

// Only a validation failure can use the saved diagnostic. A newer foreground
// job may have superseded the check's snapshot, so verify the current card
// separately before allowing the toast to omit or expire its reason.
func (m *Model) profileCheckReason(v resultMsg, id string) (reason string, onCard bool) {
	if !v.hasSnapshot || v.err == nil {
		return "", false
	}
	info := profileview.Find(&v.snapshot, id)
	if info == nil || !info.MatchesValidationFailure(v.err) {
		return "", false
	}
	return profileview.FailureReason(m.locale, info.ValidationFailure), profileCardShowsFailure(&m.snapshot, info)
}

func profileCardShowsFailure(s *app.Snapshot, info *app.ProfileInfo) bool {
	card := profileview.Find(s, info.ID)
	return card != nil && !card.Validated && card.ValidationFailure == info.ValidationFailure && slices.Contains(s.Profiles, info.ID)
}

// An inline notice relies on the previous card for its diagnosis. A later
// snapshot can replace that diagnosis while the notice is still visible.
func (m *Model) reconcileProfileNotices(next *app.Snapshot) {
	for i := range m.notification.Items {
		item := &m.notification.Items[i]
		if item.InlineProfileID == "" || item.InlineFallback == "" {
			continue
		}
		info := profileview.Find(&m.snapshot, item.InlineProfileID)
		if info == nil || profileCardShowsFailure(next, info) {
			continue
		}
		item.InlineFallback = ""
		// Also invalidate any expiry already queued for the old card.
		item.Remaining, item.Started = 0, time.Time{}
	}
}

// Keep the saved outcome visible when the second phase fails.
func (m *Model) finishImportFailure(result resultMsg) {
	saved := result.completedImport
	if saved == nil || result.err == nil {
		return
	}
	name := profile.DisplayName(saved.Name, saved.ID)
	savedMessage := m.tr("feedback.profile_created", name)
	if result.actionSucceeded {
		m.failure = m.tr("feedback.refresh_failed", savedMessage)
		m.notification.operation.standaloneFailure = true
		return
	}
	if m.messageInformational {
		m.message = savedMessage + "\n" + m.tr("profiles.validation_canceled")
		return
	}
	if !saved.AutoActivate {
		m.failure = savedMessage + "\n" + m.failure
	}
}

// The saved selection and a running core are distinct observations. A
// successful commit alone cannot establish which profile is now in use.
func (m *Model) finishProfileSelection(result resultMsg) {
	key := m.notification.operation.Key
	if !strings.HasPrefix(key, "profile.apply:") || !result.hasSnapshot || m.notification.critical || m.messageInformational {
		return
	}
	s := result.snapshot
	noProfile := s.Applied == "" || s.Applied == "default"
	targetConfirmed := key == notificationKey("profile.apply", s.Applied)
	name := profileview.Name(&s, s.Applied, m.locale)
	current := m.tr("feedback.current", name)
	if noProfile {
		current = m.tr("profiles.none_selected")
	}
	running := s.Service.Active && s.Service.State == "active"
	stopped := !s.Service.Active && s.Service.State == "inactive"
	runtimeKnown := s.Installed && s.ServiceError == "" && (stopped || running && s.APIError == "")
	if result.err != nil {
		_, m.notification.reasonOnPage = m.profileCheckReason(result, m.notification.operation.profileID)
		if !targetConfirmed && s.Applied == result.previousProfile && runtimeKnown {
			// Preserve the concrete failure in Details when its text does not fit a card.
			withReason := current + "\n" + m.failure
			if ansi.StringWidth(withReason) <= 200 {
				m.failure = withReason
			} else {
				m.failure = m.tr("feedback.switch_failed", current)
			}
		}
		return
	}
	if !result.actionSucceeded {
		return
	}
	if !targetConfirmed {
		m.failure = m.tr("feedback.selection_changed", current)
		return
	}
	// Manual selection also validates the saved subscription.
	m.resolveNotificationIssue(notificationKey("profile.validate", s.Applied))
	if !runtimeKnown {
		m.failure = m.tr("feedback.runtime_unconfirmed", result.success)
		switch {
		case s.ServiceError != "":
			m.notification.details = m.locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic)
		case s.Service.Active && s.APIError != "":
			m.notification.details = m.locale.Diagnostic(s.APIError, s.APIDiagnostic)
		}
		return
	}
	m.message = m.tr("feedback.selected", name)
	if result.completedImport != nil {
		m.message = m.tr("profiles.imported_selected", name)
		if stopped {
			m.message += "\n" + m.tr("feedback.next_start")
		}
	}
}

func (m *Model) finishProfileInput(v resultMsg) {
	if v.err != nil && m.notification.operation.profileImport && strings.HasPrefix(m.notification.operation.Key, "profile.add:") && !diag.CancellationOnly(v.err) {
		m.notification.operation.Context = m.tr("profiles.import_failed")
	}
	if m.profilesUI.Importing {
		if v.savedProfile != nil {
			m.profilesUI.URL.Reset()
		}
		m.profilesUI.Importing = false
	}
	if m.form == "profile-document" && v.actionSucceeded {
		m.closeProfileEditor()
		m.notification.operation.Dialog = false
	}
	if m.profileFieldsForm() && m.profileDialogs.fields.submitting {
		m.profileDialogs.fields.submitting = false
		if v.actionSucceeded {
			if m.form == "profile-create" {
				m.notification.operation.Dialog = false
			}
			m.closeProfileCreate()
		} else if m.form == "profile-create" {
			m.profileDialogs.fields.resultOperation = m.notification.operation.ID
		} else if issue, ok := errors.AsType[*diag.Error](v.err); ok {
			switch issue.Code {
			case "diagnostic.profile.missing":
				// The save can confirm removal even if the follow-up snapshot fails.
				m.profileDialogs.fields.settingsRemoved = true
			case "diagnostic.profile.emptyName":
				m.profileCreateSetField(profileCreateName)
				m.profileDialogs.fields.invalid = m.focus
			case "diagnostic.source.invalidUserAgent":
				if !m.profileFieldDisabled(profileCreateUserAgent) && m.profileDialogs.fields.remoteSource() {
					m.profileCreateSetField(profileCreateUserAgent)
					m.profileDialogs.fields.invalid = m.focus
				}
			}
		}
	}
}
