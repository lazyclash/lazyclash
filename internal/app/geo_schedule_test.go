package app

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func geoScheduleEdit(t *testing.T, a *App, interval string) CoreSettingsEdit {
	t.Helper()
	_, generation, err := a.load()
	testutil.NoError(t, err)
	return CoreSettingsEdit{Generation: generation, Geo: &mihomo.GeoSchedule{Enabled: true, Interval: interval}}
}

func TestGeoScheduleEditIsAtomic(t *testing.T) {
	a, svc := runningApp(t)
	reloads := 0
	onProfileReload(t, a, func() int { reloads++; return http.StatusNoContent })
	edit := geoScheduleEdit(t, a, "036")
	if review, err := a.SaveCoreSettings(t.Context(), edit, nil); err != nil || review != nil {
		t.Fatal("ordinary edit did not commit", err)
	}
	m, target, err := a.load()
	if err != nil || m.CoreSettings.GeoAutoUpdate != "on" || m.CoreSettings.GeoUpdateInterval != "36" || reloads != 1 || len(svc.actions) > 0 {
		t.Fatal("schedule was not saved together", err)
	}
	if _, err := a.SaveCoreSettings(t.Context(), edit, nil); err == nil {
		t.Fatal("accepted stale schedule")
	}
	edit = geoScheduleEdit(t, a, "0")
	if _, err := a.SaveCoreSettings(t.Context(), edit, nil); err == nil {
		t.Fatal("accepted invalid schedule")
	}
	if _, current, err := a.load(); err != nil || current != target || reloads != 1 {
		t.Fatal("invalid edits changed the generation")
	}
	edit.Geo.Enabled = false
	if review, err := a.SaveCoreSettings(t.Context(), edit, nil); err != nil || review != nil {
		t.Fatal("failed to disable updates", err)
	}
	if m, _, err = a.load(); err != nil || m.CoreSettings.GeoAutoUpdate != "off" || m.CoreSettings.GeoUpdateInterval != "36" {
		t.Fatal("disabling updates overwrote the interval", err)
	}
}

func requireGeoReview(t *testing.T, a *App) (CoreSettingsEdit, *CoreRestartConfirmation) {
	t.Helper()
	edit := geoScheduleEdit(t, a, "30")
	confirmation, err := a.SaveCoreSettings(t.Context(), edit, nil)
	if err != nil || confirmation == nil {
		t.Fatalf("expected restart confirmation, got %v", err)
	}
	return edit, confirmation
}

func requireStaleGeoReview(t *testing.T, a *App, edit CoreSettingsEdit, confirmation *CoreRestartConfirmation) {
	t.Helper()
	_, err := a.SaveCoreSettings(t.Context(), edit, confirmation)
	if issue, ok := errors.AsType[*diag.Error](err); !ok || issue.Code != "diagnostic.settings.coreEditChanged" {
		t.Fatalf("expected stale confirmation, got %v", err)
	}
}

func TestGeoScheduleConfirmationRejectsChangedReview(t *testing.T) {
	for _, name := range []string{"setting", "value", "missing setting", "generation", "reinstalled", "PID", "reused PID", "stopped", "zero"} {
		t.Run(name, func(t *testing.T) {
			a, svc := runningApp(t)
			status := service.Status{Active: true, State: "active", PID: 55, StartTimestampMonotonic: 100}
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			_, _, data := a.paths()
			write(t, filepath.Join(data, "GeoSite.dat"), geotest.GeoSite())
			a.Validate = func(ctx context.Context, _, _, dir string) error {
				return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), bytes.ReplaceAll(geotest.GeoSite(), []byte("example.com"), []byte("example.org")), 0600)
			}
			edit, confirmation := requireGeoReview(t, a)
			switch name {
			case "setting":
				edit.Geo.Enabled = false
			case "value":
				edit.Geo.Interval = "120"
			case "missing setting":
				edit.Geo = nil
			case "generation":
				originalValidate := a.Validate
				a.Validate = func(context.Context, string, string, string) error { return nil }
				testutil.NoError(t, a.SetCoreSetting(t.Context(), "unified-delay", "on"))
				a.Validate = originalValidate
			case "reinstalled":
				a.Service = svc
				svc.active = false
				testutil.NoError(t, a.RemoveCore(t.Context()))
				testutil.NoError(t, installTestCore(t.Context(), a, ""))
				svc.active = true
				a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) { return status, ctx.Err() }}
			case "PID":
				status.PID++
			case "reused PID":
				status.StartTimestampMonotonic++
			case "stopped":
				status = service.Status{State: "inactive"}
			case "zero":
				confirmation = &CoreRestartConfirmation{}
			}
			_, old, err := a.load()
			testutil.NoError(t, err)
			requireStaleGeoReview(t, a, edit, confirmation)
			if _, actual, err := a.load(); err != nil || actual != old || len(svc.actions) != 0 {
				t.Fatalf("stale review changed generation or service: actions=%v error=%v", svc.actions, err)
			}
		})
	}
}

func TestGeoScheduleReviewIncludesGeoRestart(t *testing.T) {
	a, svc := installedApp(t)
	settings := availableSettings(t)
	settings.MixedPort = 0
	plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
	testutil.NoError(t, err)
	applyFixtureSettings(t, t.Context(), a, plan)
	svc.active = true
	_, _, data := a.paths()
	live := filepath.Join(data, "GeoSite.dat")
	original := geotest.GeoSite()
	write(t, live, original)
	updated := bytes.ReplaceAll(original, []byte("example.com"), []byte("example.org"))
	validated := updated
	a.Validate = func(ctx context.Context, _, _, dir string) error {
		return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), validated, 0600)
	}
	edit, confirmation := requireGeoReview(t, a)
	validated = bytes.ReplaceAll(original, []byte("example.com"), []byte("example.net"))
	requireStaleGeoReview(t, a, edit, confirmation)
	validated = original // The same edit now only needs a reload.
	requireStaleGeoReview(t, a, edit, confirmation)
	if !bytes.Equal(read(t, live), original) || len(svc.actions) != 0 {
		t.Fatal("preview or stale review touched the live files or service")
	}
	validated = updated
	if _, err := a.SaveCoreSettings(t.Context(), edit, confirmation); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, live), updated) || !slices.Equal(svc.actions, []string{"stop", "restart"}) {
		t.Fatalf("GEO changes did not follow the confirmed restart transaction: %v", svc.actions)
	}
}
