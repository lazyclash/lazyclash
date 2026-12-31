package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/service"
)

// CoreSettingsEdit holds one change against the generation the user saw.
// Exactly one of IPv6 ("on" or "off"), Geo and DNS may be set.
type CoreSettingsEdit struct {
	Generation string
	IPv6       string
	Geo        *mihomo.GeoSchedule
	DNS        *mihomo.DNSOverride // Full preset, including when it is not applied.
}

func (e CoreSettingsEdit) singleSetting() bool {
	if e.IPv6 != "" {
		return e.Geo == nil && e.DNS == nil
	}
	return (e.Geo == nil) != (e.DNS == nil)
}

// CoreRestartConfirmation binds a restart to the reviewed edit, installed
// generation, running process and validated GEO files.
type CoreRestartConfirmation struct{ guard string }

func staleCoreEdit() error {
	return diag.New("diagnostic.settings.coreEditChanged", "The configuration or running core changed. Reopen the settings and try again.")
}

// SaveCoreSettings publishes all fields together. A non-nil result means
// nothing was published and the caller must confirm before restarting.
func (a *App) SaveCoreSettings(ctx context.Context, edit CoreSettingsEdit, confirmation *CoreRestartConfirmation) (*CoreRestartConfirmation, error) {
	var required *CoreRestartConfirmation
	err := a.locked(ctx, func() error {
		m, base, err := a.loadCurrent()
		if err != nil {
			return err
		}
		required, err = a.saveCoreSettingsLocked(ctx, m, base, edit, confirmation)
		return err
	})
	return required, err
}

func (a *App) saveCoreSettingsLocked(ctx context.Context, m manifest, base deployedConfig, edit CoreSettingsEdit, confirmation *CoreRestartConfirmation) (*CoreRestartConfirmation, error) {
	if base.target != edit.Generation || !edit.singleSetting() {
		return nil, staleCoreEdit()
	}
	previous := m.CoreSettings
	cfg, err := a.coreEditConfig(ctx, base.raw, &m, edit)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		if confirmation != nil {
			return nil, staleCoreEdit()
		}
		return nil, nil
	}
	candidate, err := a.checkCoreChange(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	defer candidate.Close()
	review := restartReview{confirmation: confirmation}
	change := generationUpdate{apply: controller.Client.Reload}
	change.authorize = func(status service.Status, restart bool) (bool, error) {
		return review.authorize(a, base.target, status, restart, edit, cfg, candidate)
	}
	err = a.publishCoreSettings(ctx, base.target, m, previous, cfg, candidate, change)
	return review.required, err
}

// Both visual settings and YAML edits bind confirmation to the exact change
// and the running core observed during preflight.
type restartReview struct {
	confirmation, required *CoreRestartConfirmation
}

// A previous restart approval cannot be reused if the impact changed.
func (r *restartReview) withoutRestart() error {
	if r != nil && r.confirmation != nil {
		return staleCoreEdit()
	}
	return nil
}

func (r *restartReview) authorize(a *App, target string, status service.Status, restart bool, edit any, cfg []byte, candidate *geoCandidate) (bool, error) {
	if !restart {
		err := r.withoutRestart()
		return err == nil, err
	}
	generation, err := a.generationGuard(target)
	if err != nil {
		return false, err
	}
	identity, err := json.Marshal([]any{
		a.Home, a.Name, generation, status.State, profileProcess(status),
		edit, digest(cfg), candidate.Before, candidate.After, candidate.Sources,
	})
	if err != nil {
		return false, err
	}
	guard := digest(identity)
	if r.confirmation == nil {
		r.required = &CoreRestartConfirmation{guard}
		return false, nil
	}
	if r.confirmation.guard != guard {
		return false, staleCoreEdit()
	}
	return true, nil
}

func (a *App) coreEditConfig(ctx context.Context, raw []byte, m *manifest, edit CoreSettingsEdit) ([]byte, error) {
	if edit.IPv6 != "" {
		next, err := m.CoreSettings.With("ipv6", edit.IPv6)
		if err != nil || next == m.CoreSettings {
			return nil, err
		}
		m.CoreSettings = next
		cfg, err := mihomo.WithGeneralSettings(raw, next)
		if err != nil || !m.TUN {
			return cfg, err
		}
		// Rebuild from the pinned inputs so an explicit inet6-address survives.
		// The native reload must use the new family, not the live device's.
		m.tunIPv4Only = a.detectTUNIPv4Only(ctx, *m)
		m.changedFamily = true
		return a.tunConfig(ctx, m, cfg)
	}

	if edit.Geo != nil {
		next, err := m.CoreSettings.WithGeoSchedule(*edit.Geo)
		if err != nil || next == m.CoreSettings {
			return nil, err
		}
		m.CoreSettings = next
		return mihomo.WithGeneralSettings(raw, next)
	}
	next, err := edit.DNS.Normalize()
	if err != nil || next == m.DNSOverride {
		return nil, err
	}
	if !next.Enabled && !m.DNSOverride.Enabled {
		// Editing an inactive preset changes only the manifest. Keep the
		// deployed bytes, including any temporary TUN adjustments, intact.
		m.DNSOverride = next
		return raw, nil
	}
	// Rebuild from the applied inputs, never the current library or the
	// effective YAML. Clearing an option must recover the exact prior layer.
	m.DNSOverride = next
	built, err := a.buildAppliedRecipe(ctx, *m)
	if err != nil {
		return nil, err
	}
	m.useBuild(built)
	return built.config, nil
}
