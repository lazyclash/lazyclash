package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
)

// ProfileDraft contains the user-facing metadata for a new complete profile.
// Address may be an HTTP(S) URL or an absolute local file path. The address is saved for refresh.
type ProfileDraft struct {
	Name           string
	Description    string
	Address        string
	UserAgent      string
	TimeoutSeconds int
	ProxyUpdates   bool
}

// ProfileImportResult describes what committed, including when selection failed.
type ProfileImportResult struct {
	ID       string
	Name     string
	Selected bool
}

// ProfileSaveResult identifies the saved snapshot and whether this import
// should activate it. The private guard binds that decision to the saved state.
type ProfileSaveResult struct {
	ProfileInfo
	Position     int // Zero-based index in the committed library order.
	AutoActivate bool
	// SourceRejected means reading or validating the source failed before
	// any write was attempted. The caller can keep its current observation.
	SourceRejected bool
	guard          string
}

// ImportProfile validates the downloaded snapshot with the current settings.
// A saved entry is returned even if its validation or selection fails.
func (a *App) ImportProfile(ctx context.Context, draft ProfileDraft) (ProfileImportResult, error) {
	saved, err := a.SaveProfile(ctx, draft)
	result := ProfileImportResult{ID: saved.ID, Name: saved.Name}
	if err != nil {
		return result, err
	}
	err = a.CompleteProfileImport(ctx, saved)
	if errors.Is(err, ErrProfileAutoSelectionSkipped) {
		return result, nil
	}
	if err != nil && (!saved.AutoActivate || diag.CancellationOnly(err)) {
		return result, diag.New("diagnostic.profile.savedNotValidated", "subscription %s was saved; validation did not complete: %w", profile.DisplayName(saved.Name, saved.ID), err)
	}
	result.Selected = saved.AutoActivate && err == nil
	return result, err
}

// SaveProfile checks the source format and commits the subscription without
// starting core validation or changing the selected configuration.
func (a *App) SaveProfile(ctx context.Context, draft ProfileDraft) (ProfileSaveResult, error) {
	var result ProfileSaveResult
	if draft.Name != "" && profile.CleanName(draft.Name) == "" {
		return result, diag.New("diagnostic.profile.emptyName", "profile name must not be empty")
	}
	draft.Description = profile.CleanDescription(draft.Description)
	draft.Address = strings.TrimSpace(draft.Address)
	userAgent, err := profile.SourceUserAgent(draft.Address, draft.UserAgent)
	if err != nil {
		return result, err
	}
	timeout, err := profile.SourceTimeoutSeconds(draft.Address, draft.TimeoutSeconds)
	if err != nil {
		return result, err
	}
	proxy := draft.ProxyUpdates && profile.IsRemoteSource(draft.Address)
	var installation string
	err = a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		installation = m.ID
		_, _, err = a.library().Load()
		return err
	})
	if err != nil {
		return result, err
	}
	download, err := a.fetchProfileSource(ctx, profileSourceUpdate{
		target: profileDownloadTarget{installation: installation}, address: draft.Address,
		userAgent: userAgent, timeoutSeconds: timeout, proxyUpdates: proxy,
	})
	if err != nil {
		result.SourceRejected = !diag.RequiresAttention(err)
		return result, err
	}
	err = a.locked(ctx, func() error {
		m, target, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		if m.ID != installation || !download.source.StillAvailable(draft.Address) {
			return profileDownloadChanged()
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		id, err := a.library().NewID(lib)
		if err != nil {
			return err
		}
		selectFirst := len(lib.Profiles) == 0 && m.Applied == "default"
		revision := profile.Hash(download.source.Raw)
		entry := profile.Record{
			Spec:           profile.Spec{Core: "mihomo", Revision: revision, Source: string(download.source.Raw)},
			ProviderName:   profile.ProviderName(download.source.Headers),
			Description:    draft.Description,
			Address:        draft.Address,
			UserAgent:      userAgent,
			TimeoutSeconds: timeout,
			ProxyUpdates:   proxy,
			UpdatedAt:      time.Now().UTC(),
			Quota:          profile.ParseQuota(download.source.Headers),
		}
		lib.Profiles[id] = entry
		lib.SetName(id, profile.ResolveName(draft.Name, download.source.Headers, draft.Address))
		info, err := a.profileInfo(lib, id, m)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := a.library().Save(lib, old); err != nil {
			return err
		}
		result = ProfileSaveResult{
			ProfileInfo:  info,
			Position:     slices.Index(lib.OrderedProfileIDs(), id),
			AutoActivate: selectFirst,
		}
		result.guard = result.importGuard(m.ID, target, lib.Profiles[id])
		return nil
	})
	return result, err
}

// Auto-selection requires the original entry and generation. An inactive
// import can finish after a rename or a change of the active subscription.
func (saved ProfileSaveResult) importGuard(installation, target string, entry profile.Record) string {
	state := []any{installation, saved.ID, entry.Spec, entry.UpdatedAt}
	if saved.AutoActivate {
		state = []any{installation, saved.ID, entry, target}
	}
	raw, _ := json.Marshal(state)
	return digest(raw)
}

// CompleteProfileImport validates the committed snapshot. Automatic selection
// publishes its own validated candidate in a single pass.
func (a *App) CompleteProfileImport(ctx context.Context, saved ProfileSaveResult) error {
	check := savedValidation{id: saved.ID, auto: saved.AutoActivate}
	err := check.run(ctx, a, &saved)
	// Canceling a download cannot leave selection in doubt. Preserve the
	// stronger warning once publication (and possible rollback) has begun.
	if err != nil && saved.AutoActivate && (check.publishing || !diag.CancellationOnly(err)) {
		return diag.New("diagnostic.profile.firstImportNotApplied", "subscription %s was saved, but automatic selection could not be confirmed: %w", profile.DisplayName(saved.Name, saved.ID), err)
	}
	return err
}

// Called under the instance lock, before reading or downloading a source.
func (a *App) profileImportTarget() (manifest, string, error) {
	m, target, err := a.load()
	if a.installationAbsent(err) {
		return manifest{}, "", diag.New("diagnostic.profile.installForImport", "Mihomo is not installed")
	}
	return m, target, err
}
