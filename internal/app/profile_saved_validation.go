package app

import (
	"bytes"
	"context"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// ErrProfileAutoSelectionSkipped means the check succeeded, but a newer
// selection took precedence while the first subscription was being checked.
var ErrProfileAutoSelectionSkipped = validationChanged()

type savedValidation struct {
	id, installation, binary, target, stamp string
	entry                                   profile.Record
	auto, publishing                        bool
	status                                  service.Status
	built                                   profileBuild
	candidate                               *geoCandidate
}

// Capture private inputs and commit under the instance lock, but never hold
// it while waiting for Mihomo or the network. Retries use the same path and
// never select a profile.
func (v *savedValidation) run(ctx context.Context, a *App, saved *ProfileSaveResult) error {
	err := a.locked(ctx, func() error {
		return v.prepare(ctx, a, saved)
	})
	if v.candidate != nil {
		defer v.candidate.Close()
	}
	if err != nil {
		return err
	}
	bin, _, _ := a.paths()
	checkErr := a.validateGeoCandidate(ctx, bin, v.built.config, v.candidate)
	if err := ctx.Err(); err != nil {
		return err
	}
	return a.locked(ctx, func() error {
		return v.commit(ctx, a, checkErr)
	})
}

func validationChanged() error {
	return diag.New("diagnostic.profile.activationChanged", "the selected configuration or saved subscription has changed")
}

func (v *savedValidation) prepare(ctx context.Context, a *App, saved *ProfileSaveResult) error {
	m, target, err := a.profileImportTarget()
	if err != nil {
		return err
	}
	lib, old, err := a.library().Load()
	if err != nil {
		return err
	}
	entry, ok := lib.Profiles[v.id]
	if saved != nil && (!ok || v.auto && m.Applied != "default" || saved.guard != saved.importGuard(m.ID, target, entry)) {
		return validationChanged()
	}
	if !ok {
		return diag.New("diagnostic.profile.missing", "profile does not exist")
	}
	if v.auto {
		v.status, err = a.profileServiceStatus(ctx)
		if err != nil {
			return err
		}
	}
	v.installation, v.binary, v.target = m.ID, m.BinarySHA, target
	v.stamp, v.entry = m.validationStamp(lib.Global), entry
	v.built, err = a.buildProfile(ctx, lib, v.id, m, false)
	if err == nil {
		v.candidate, err = a.stageGeoCandidate(ctx, v.built.config)
		if err != nil {
			err = profileValidationError(v.id, err)
		}
	}
	if err != nil {
		return a.recordProfileValidation(ctx, lib, old, v.id, m, v.built.notices, err)
	}
	v.candidate.release, err = store.TryLockFile(ctx, v.candidate.stage, "owner")
	return err
}

func (v *savedValidation) commit(ctx context.Context, a *App, checkErr error) error {
	m, target, err := a.profileImportTarget()
	if err != nil {
		return err
	}
	lib, old, err := a.library().Load()
	if err != nil {
		return err
	}
	entry, ok := lib.Profiles[v.id]
	if !ok || m.ID != v.installation || m.BinarySHA != v.binary || m.validationStamp(lib.Global) != v.stamp ||
		entry.Spec != v.entry.Spec || !entry.UpdatedAt.Equal(v.entry.UpdatedAt) || v.auto && entry != v.entry ||
		entry.Validated != v.entry.Validated || entry.ValidatedGlobal != v.entry.ValidatedGlobal ||
		entry.ValidationFailure != v.entry.ValidationFailure {
		return validationChanged()
	}
	// Also verify that the stored source still exists and matches its digest.
	// Switching profiles can advance the generation without changing the
	// effective configuration of the subscription we just checked.
	recipe, _, err := a.recipeRecord(lib, v.id)
	if err != nil {
		return err
	}
	if target != v.target {
		current, err := a.buildProfileRecipe(ctx, recipe, m, false)
		if err != nil || !bytes.Equal(current.config, v.built.config) {
			return validationChanged()
		}
	}
	if checkErr != nil {
		checkErr = profileValidationError(v.id, checkErr)
	}
	if err := a.recordProfileValidation(ctx, lib, old, v.id, m, v.built.notices, checkErr); err != nil || !v.auto {
		return err
	}
	if target != v.target || m.Applied != "default" {
		return ErrProfileAutoSelectionSkipped
	}
	v.publishing = true
	return a.publishProfileSelection(ctx, target, m, v.built, v.status, v.candidate)
}
