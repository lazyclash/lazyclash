package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/store"
)

func generationReport(t *testing.T, a *App) GenerationStats {
	t.Helper()
	stats, err := a.GenerationStats(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return stats
}

func TestGenerationStatsCountPinnedHistoryAfterProfileDeletion(t *testing.T) {
	a, svc := installedApp(t)
	addFixtureProfile(t, a, "private")
	base := filepath.Join(a.Home, "installation")
	if err := a.SetMode(t.Context(), "global"); err != nil {
		t.Fatal(err)
	}
	m, target, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(base, target, generationRecipeSourceFile)
	original := read(t, source)
	if err := a.DeleteProfileWithReplacement(t.Context(), m.Applied, "default"); err != nil {
		t.Fatal(err)
	}
	var size int64
	err = filepath.WalkDir(filepath.Join(base, "generations"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			size += int64(len(read(t, path)))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := GenerationStats{Count: 2, LogicalBytes: size, SourceCopies: 1, SourceBytes: int64(len(original)), Current: 1, History: 1}
	if got := generationReport(t, a); got != want || len(svc.actions) != 0 {
		t.Fatalf("report = %+v, want %+v", got, want)
	}
	edited := bytes.Repeat([]byte("x"), len(original))
	write(t, source, edited)
	want.History--
	want.Unverified++
	if got := generationReport(t, a); got != want || !bytes.Equal(edited, read(t, source)) {
		t.Fatalf("modified pin: %+v, want %+v", got, want)
	}
}

func TestGenerationStatsLeaveCoreRecoveryPending(t *testing.T) {
	a, svc := installedApp(t)
	if err := a.SetMode(t.Context(), "global"); err != nil {
		t.Fatal(err)
	}
	j := stageCoreRecovery(t, a, true, true, false)
	journal := filepath.Join(a.Home, "core-pending.json")
	raw := read(t, journal)
	got := generationReport(t, a)
	if got.Count != 3 || got.Current != 1 || got.Recovery != 2 || got.History != 1 || got.Unverified != 0 || got.Incomplete {
		t.Fatalf("report during interrupted core upgrade: %+v", got)
	}
	current, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
	if err != nil || current != j.New || !bytes.Equal(raw, read(t, journal)) || len(svc.actions) != 0 {
		t.Fatal("stats must not recover or switch the active instance", err)
	}
	path := filepath.Join(a.Home, "installation", j.Old, "manifest.json")
	write(t, path, append(read(t, path), '\n'))
	if got := generationReport(t, a); got.Unverified != 1 || got.Recovery != 2 {
		t.Fatalf("modified manifest lost transaction protection: %+v", got)
	}
}

func TestGenerationStatsRespectGeoBarrierAndGuard(t *testing.T) {
	a, _ := installedApp(t)
	m, old, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(a.Home, "installation")
	current := filepath.Join(base, "current")
	next, err := a.writeGeneration(base, m, read(t, filepath.Join(current, "config.yaml")))
	if err != nil {
		t.Fatal(err)
	}
	p := pending{Old: old, New: next, Geo: &geoTransition{Kinds: map[string]bool{"geosite": true}}}
	if p.OldGuard, err = a.generationGuard(old); err != nil {
		t.Fatal(err)
	}
	if p.NewGuard, err = a.generationGuard(next); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Home, "apply-pending.json")
	write(t, path, raw)
	if err := store.Switch(current, geoBarrier(old), old); err != nil {
		t.Fatal(err)
	}
	got := generationReport(t, a)
	if got.Count != 2 || got.Current != 1 || got.Recovery != 2 || got.History != 0 || got.Unverified != 0 || got.Incomplete {
		t.Fatalf("GEO startup barrier: %+v", got)
	}
	if link, err := os.Readlink(current); err != nil || link != geoBarrier(old) || !bytes.Equal(raw, read(t, path)) {
		t.Fatal("stats modified the barrier or journal", err)
	}
	path = filepath.Join(base, next, "manifest.json")
	write(t, path, append(read(t, path), '\n'))
	if got := generationReport(t, a); got.Unverified != 1 || got.Recovery != 2 {
		t.Fatalf("modified guarded generation: %+v", got)
	}
}

func TestGenerationStatsConservativelyProtectWholeTree(t *testing.T) {
	a, _ := installedApp(t)
	if err := a.SetMode(t.Context(), "global"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"install-pending.json", "remove-pending.json", "core-pending.json", "apply-pending.json"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(a.Home, name)
			raw := []byte("interrupted")
			write(t, path, raw)
			got := generationReport(t, a)
			if got.Count != 2 || got.Current != 1 || got.Recovery != 2 || got.History != 0 || !bytes.Equal(raw, read(t, path)) {
				t.Fatalf("journal did not protect the entire tree: %+v", got)
			}
			if (name == "core-pending.json" || name == "apply-pending.json") && !got.Incomplete {
				t.Fatal("cannot trust the references of a corrupt journal")
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGenerationStatsSkipSymlinks(t *testing.T) {
	a, _ := installedApp(t)
	_, target, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	initial := generationReport(t, a)
	base := filepath.Join(a.Home, "installation")
	external := t.TempDir()
	write(t, filepath.Join(external, generationRecipeSourceFile), []byte("private"))
	if err := os.Symlink(external, filepath.Join(base, "generations", "g-"+randomID())); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(external, generationRecipeSourceFile), filepath.Join(base, target, generationRecipeSourceFile)); err != nil {
		t.Fatal(err)
	}
	want := initial
	want.Unverified, want.Incomplete = 1, true
	if got := generationReport(t, a); got != want {
		t.Fatalf("unexpected size or verification for symlink: %+v, want %+v", got, want)
	}
}

func TestGenerationStatsHonorReadLockCancellation(t *testing.T) {
	a, _ := installedApp(t)
	locked, err := store.Lock(t.Context(), a.Home)
	if err != nil {
		t.Fatal(err)
	}
	defer locked()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.GenerationStats(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled observation: %v", err)
	}
}

func TestGenerationStatsMissingCurrentKeepsHistoryUnverified(t *testing.T) {
	a, _ := installedApp(t)
	base := filepath.Join(a.Home, "installation")
	current := filepath.Join(base, "current")
	_, active, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Switch(current, "generations/g-"+randomID(), active); err != nil {
		t.Fatal(err)
	}
	if got := generationReport(t, a); got.Count != 1 || got.Current != 0 || got.Unverified != 1 || !got.Incomplete || got.History != 0 {
		t.Fatalf("lost current generation incorrectly classified as history: %+v", got)
	}
}

func TestGenerationStatsIgnoreDetachedTree(t *testing.T) {
	a, _ := installedApp(t)
	base := filepath.Join(a.Home, "installation")
	if err := os.Rename(base, filepath.Join(a.Home, ".removing")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.Home, "remove-pending.json")
	write(t, path, []byte("interrupted"))
	if got := generationReport(t, a); got != (GenerationStats{Incomplete: true}) {
		t.Fatalf("unexpectedly visited detached files: %+v", got)
	}
	assertMissing(t, base)
	if string(read(t, path)) != "interrupted" {
		t.Fatal("changed pending removal")
	}
}

func TestGenerationStatsKeepPrivateDataOutOfJSON(t *testing.T) {
	home := filepath.Join(t.TempDir(), "absent-instance")
	a := &App{Home: home, Name: "lazyclash-stats"}
	if got := generationReport(t, a); got != (GenerationStats{}) {
		t.Fatalf("unexpected report for absent instance: %+v", got)
	}
	if _, err := os.Lstat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("observation created a data directory: %v", err)
	}
	base := filepath.Join(home, "installation")
	target := "generations/g-0123456789abcdef12345678"
	if err := os.MkdirAll(filepath.Join(base, target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(base, "current")); err != nil {
		t.Fatal(err)
	}
	const private = "sensitive-profile-name"
	for _, file := range []string{"manifest.json", "recipe-source.yaml", "config.yaml"} {
		if err := os.WriteFile(filepath.Join(base, target, file), []byte(private), 0600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := json.Marshal(generationReport(t, a))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{home, private, target} {
		if bytes.Contains(report, []byte(value)) {
			t.Fatal("report contains private data")
		}
	}
	if _, err := os.Lstat(filepath.Join(home, ".lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("observation created a lock: %v", err)
	}
}
