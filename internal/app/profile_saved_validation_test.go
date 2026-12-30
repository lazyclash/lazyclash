package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestProfileInfoMatchesValidationFailure(t *testing.T) {
	downloadErr := func(file string, status int) error {
		return diag.New("diagnostic.config.geoHTTP", "could not download %s (HTTP %d)", file, status)
	}
	cause := downloadErr("GeoSite.dat", 503)
	err := profileValidationError("work", cause)
	info := ProfileInfo{ID: "work", ValidationFailure: validationFailure(err)}
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"same check", err, true},
		{"first import", diag.New("diagnostic.profile.firstImportNotApplied", "saved %s: %w", "Example", err), true},
		{"build", diag.New("diagnostic.profile.build", "profile %s could not be built: %w", "work", cause), true},
		{"other profile", profileValidationError("other", cause), false},
		{"other file", profileValidationError("work", downloadErr("GeoIP.dat", 503)), false},
		{"other status", profileValidationError("work", downloadErr("GeoSite.dat", 404)), false},
		{"diagnostic outside validation", cause, false},
		{"failed to save", errors.Join(err, errors.New("could not save validation result")), false},
		{"success", nil, false},
	} {
		if got := info.MatchesValidationFailure(tc.err); got != tc.want {
			t.Errorf("%s: match = %v, want %v", tc.name, got, tc.want)
		}
	}
	info.Validated = true
	if info.MatchesValidationFailure(err) {
		t.Fatal("a successful card cannot explain a failed check")
	}
}

func TestSavedValidationAllowsIndependentProfileWork(t *testing.T) {
	a, peer, _, _ := concurrentProfileApps(t, 0)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := fixtureFile(t, "slow.yaml", []byte(initialSubscription))
	slow, err := a.SaveProfile(ctx, ProfileDraft{Name: "Slow", Address: path})
	testutil.NoError(t, err)
	started, release := make(chan string, 1), make(chan struct{})
	a.Validate = func(ctx context.Context, _, config, _ string) error {
		started <- config
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			_, err := os.Stat(config)
			return err
		}
	}
	done := make(chan error, 1)
	go func() { done <- a.CompleteProfileImport(ctx, slow) }()
	var config string
	select {
	case config = <-started:
	case err := <-done:
		t.Fatalf("validator never started: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	fast, err := peer.ImportProfile(ctx, ProfileDraft{Name: "Fast", Address: fixtureFile(t, "fast.yaml", []byte(secondSubscription))})
	testutil.NoError(t, err)
	testutil.NoError(t, peer.Apply(ctx, fast.ID))
	testutil.NoError(t, setTestProfileDescription(ctx, peer, fast.ID, "edited"))
	summary, err := peer.RefreshAllProfiles(ctx, slow.ID)
	testutil.NoError(t, err)
	if summary != (ProfileRefreshSummary{Updated: 1}) {
		t.Fatalf("batch included checking card: %+v", summary)
	}
	_, err = peer.Snapshot(ctx)
	testutil.NoError(t, err)
	if _, err := os.Stat(config); err != nil {
		t.Fatalf("recovery removed a live validation: %v", err)
	}
	close(release)
	if err := <-done; !errors.Is(err, ErrProfileAutoSelectionSkipped) {
		t.Fatalf("first import did not yield to manual selection: %v", err)
	}
	assertMissing(t, filepath.Dir(config))
	m, _, err := a.load()
	testutil.NoError(t, err)
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	if m.Applied != fast.ID || !lib.Profiles[slow.ID].Validated || !lib.Profiles[fast.ID].Validated || lib.Profiles[fast.ID].Description != "edited" {
		t.Fatal("late validation lost the other card, its edits, selection, or validation")
	}
}

func TestCancelFirstValidationBeforePublicationIsNotAnUncertainSelection(t *testing.T) {
	a, _ := installedApp(t)
	saved, err := a.SaveProfile(t.Context(), ProfileDraft{
		Name: "First", Address: fixtureFile(t, "first.yaml", []byte(initialSubscription)),
	})
	testutil.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.Validate = func(context.Context, string, string, string) error {
		cancel()
		return context.Canceled
	}
	err = a.CompleteProfileImport(ctx, saved)
	if !saved.AutoActivate || !diag.CancellationOnly(err) || diag.RequiresAttention(err) {
		t.Fatalf("canceling the probe was presented as a failed deployment: %v", err)
	}
	m, _, err := a.load()
	testutil.NoError(t, err)
	info, err := a.ProfileDetails(t.Context(), saved.ID)
	testutil.NoError(t, err)
	if m.Applied != "default" || info.Validated || info.ValidationFailure.Code != "" {
		t.Fatal("canceling a validation changed the selection or recorded a failure")
	}
}

func TestSavedValidationDiscardsResultsAfterRefreshDeletionOrNewerCheck(t *testing.T) {
	for _, change := range []string{"refresh", "delete", "recheck"} {
		t.Run(change, func(t *testing.T) {
			a, peer, _, _ := concurrentProfileApps(t, 0)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			path := fixtureFile(t, "slow.yaml", []byte(initialSubscription))
			saved, err := a.SaveProfile(ctx, ProfileDraft{Name: "Slow", Address: path})
			testutil.NoError(t, err)
			var before []byte
			a.Validate = func(ctx context.Context, _, _, _ string) error {
				switch change {
				case "refresh":
					write(t, path, []byte(secondSubscription))
					testutil.NoError(t, peer.Refresh(ctx, saved.ID))
				case "delete":
					testutil.NoError(t, peer.DeleteProfileWithReplacement(ctx, saved.ID, ""))
				case "recheck":
					testutil.NoError(t, peer.ValidateSavedProfile(ctx, saved.ID))
				}
				_, before, err = a.library().Load()
				testutil.NoError(t, err)
				return errors.New("stale check failed")
			}
			err = a.ValidateSavedProfile(ctx, saved.ID)
			var d *diag.Error
			if !errors.As(err, &d) || d.Code != "diagnostic.profile.activationChanged" {
				t.Fatalf("accepted a stale check: %v", err)
			}
			_, after, err := a.library().Load()
			testutil.NoError(t, err)
			if string(before) != string(after) {
				t.Fatal("stale validation changed the library")
			}
		})
	}
}

func TestConcurrentValidationSharesGeoDownloadAndCancelsIndependently(t *testing.T) {
	a, _ := installedApp(t)
	geoDemandProbe(t, a)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	var count atomic.Int32
	site := geotest.GeoSite()
	a.DownloadGeo = func(ctx context.Context, kind, target string, _ download.Config, _ func(download.Progress)) error {
		if count.Add(1) == 1 {
			close(started)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-release:
			return os.WriteFile(target, site, 0600)
		}
	}
	path := fixtureFile(t, "geo.yaml", []byte("rules: ['GEOSITE,cn,DIRECT']\n"))
	start := func(name string, ctx context.Context) (string, <-chan error) {
		saved, err := a.SaveProfile(ctx, ProfileDraft{Name: name, Address: path})
		testutil.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- a.ValidateSavedProfile(ctx, saved.ID) }()
		return saved.ID, done
	}
	first, done := start("one", ctx)
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("download never started: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	wait := func(name string, ctx context.Context) (string, <-chan error) {
		progress := make(chan struct{}, 1)
		id, done := start(name, mihomo.WithValidationProgress(ctx, func(p download.Progress) {
			if p.Detail == "GeoSite.dat" {
				progress <- struct{}{}
			}
		}))
		select {
		case <-progress:
		case err := <-done:
			t.Fatalf("second check did not share the download: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return id, done
	}
	other, stop := context.WithCancel(ctx)
	defer stop()
	canceled, interrupted := wait("cancel", other)
	stop()
	if err := <-interrupted; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceling one waiter failed: %v", err)
	}
	last, completed := wait("three", ctx)
	close(release)
	testutil.NoError(t, <-done)
	testutil.NoError(t, <-completed)
	lib, _, err := a.library().Load()
	testutil.NoError(t, err)
	if count.Load() != 1 || !lib.Profiles[first].Validated || !lib.Profiles[last].Validated ||
		lib.Profiles[canceled].Validated || lib.Profiles[canceled].ValidationFailure.Code != "" {
		t.Fatalf("wrong shared download or cancellation result: downloads=%d", count.Load())
	}
}
