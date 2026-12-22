package app

import (
	"context"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/editor"
	"github.com/nelvko/lazyclash/internal/prefs"
)

// ReadPreferences is for read-only commands: it neither creates storage nor
// runs recovery. Writers publish preferences atomically.
func (a *App) ReadPreferences(ctx context.Context) (prefs.Values, error) {
	if err := ctx.Err(); err != nil {
		return prefs.Values{}, err
	}
	p, _, err := prefs.Read(a.SettingsDir)
	return p, err
}

func (a *App) SaveNetworkPreferences(ctx context.Context, cfg download.Config) error {
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error {
		p.Network = p.Network.WithRoute(cfg)
		return p.Network.ValidateForSave()
	})
}

// SaveClientSettings atomically changes only the requested fields. Operations
// already in flight keep their own request policy and no runtime is restarted.
func (a *App) SaveClientSettings(ctx context.Context, edits ...prefs.ClientEdit) (prefs.ClientSettings, error) {
	var saved prefs.ClientSettings
	err := prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error {
		next, _, err := p.Client.Apply(edits...)
		if err != nil {
			return err
		}
		saved, p.Client = next, next
		return nil
	})
	return saved, err
}

func (a *App) SetGuideDismissed(ctx context.Context, dismissed bool) error {
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.GuideDismissed = dismissed; return nil })
}

// SaveEditorPreference stores the user's command, or an empty string for automatic selection.
func (a *App) SaveEditorPreference(ctx context.Context, command string) error {
	command = strings.TrimSpace(command)
	if err := editor.Validate(command); err != nil {
		return err
	}
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.Editor = command; return nil })
}

// SaveLanguagePreference changes presentation only and preserves other preferences.
func (a *App) SaveLanguagePreference(ctx context.Context, language string) error {
	if language != "auto" && language != "en" && language != "zh-Hans" {
		return diag.New("language.unsupported", "Language must be auto, en or zh-Hans")
	}
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.Language = language; return nil })
}

func (a *App) SaveThemePreference(ctx context.Context, theme string) error {
	if !prefs.ValidTheme(theme) {
		return diag.New("theme.unsupported", "Theme must be Auto, Light, Dark or GTA VI")
	}
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.Theme = theme; return nil })
}

func (a *App) SaveIconStylePreference(ctx context.Context, style string) error {
	if !prefs.ValidIconStyle(style) {
		return diag.New("iconStyle.unsupported", "Unknown icon style")
	}
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.IconStyle = style; return nil })
}

func (a *App) SaveStartPagePreference(ctx context.Context, page string) error {
	if !slices.Contains(prefs.StartPages(), page) {
		return diag.New("startPage.unsupported", "Unknown start page")
	}
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.StartPage = page; return nil })
}

// SaveKeyHintsPreference changes presentation without replacing other preferences.
func (a *App) SaveKeyHintsPreference(ctx context.Context, hidden bool) error {
	return prefs.Edit(ctx, a.Home, a.SettingsDir, func(p *prefs.Values) error { p.HideKeyHints = hidden; return nil })
}

func (a *App) markHasRunLocked(ctx context.Context) error {
	p, old, err := prefs.Read(a.SettingsDir)
	if err != nil || p.HasRun {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	p.HasRun = true
	return prefs.Write(ctx, a.SettingsDir, p, old)
}
