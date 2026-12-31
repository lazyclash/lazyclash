package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/store"
)

// TUNEditor is a snapshot of the instance settings for one generation.
type TUNEditor struct {
	Generation string
	Settings   mihomo.TUNSettings
}

// An all-default form is editable. Only a missing build recipe prevents
// reproducing the current configuration when the user saves.
func (m *manifest) tunEditor(generation string) *TUNEditor {
	if m.Build == nil {
		return nil
	}
	return &TUNEditor{Generation: generation, Settings: m.TUNSettings}
}

func (a *App) GetTUNSettings(ctx context.Context) (TUNEditor, error) {
	unlock, err := store.ReadLock(ctx, a.Home)
	if err != nil {
		return TUNEditor{}, err
	}
	defer unlock()
	m, base, err := a.readCurrent(ctx)
	if err != nil {
		return TUNEditor{}, err
	}
	editor := m.tunEditor(base.target)
	if editor == nil {
		return TUNEditor{}, missingPinnedRecipe()
	}
	return *editor, nil
}

// SaveTUNSettings re-renders the same pinned subscription as the preview.
// It has no authority to change the switch, acquire a grant or start a core.
func (a *App) SaveTUNSettings(ctx context.Context, generation string, settings mihomo.TUNSettings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	return a.locked(ctx, func() error {
		m, base, err := a.loadCurrent()
		if err != nil {
			return err
		}
		if generation != base.target {
			return generationChanged()
		}
		if m.TUNSettings.Equal(settings) {
			return nil
		}
		m.TUNSettings = settings
		built, err := a.buildAppliedRecipe(ctx, m)
		if err != nil {
			return err
		}
		m.useBuild(built)
		candidate, err := a.checkCoreChange(ctx, m, built.config)
		if err != nil {
			return err
		}
		defer candidate.Close()
		return a.publishProfileRefreshUpdate(ctx, base.target, m, built.config, candidate, generationUpdate{apply: controller.Client.Reload, reloadGeo: true})
	})
}
