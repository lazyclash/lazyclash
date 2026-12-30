package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nelvko/lazyclash/internal/store"
)

// Both files live on the same filesystem as the installation. The old
// launcher stays available until the journal records a final decision.
func (a *App) stageHooks(ctx context.Context, j upgradeJournal) (result error) {
	if j.OldHook == "" || j.OldHook == j.NewHook {
		return nil
	}
	dir := j.hookBackup(a.Home)
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, a.cleanUpgradeHooks(j))
		}
	}()
	for _, file := range []struct{ name, src, hash string }{
		{"old", filepath.Join(a.Home, "installation", "lazyclash"), j.OldHook},
		{"new", "/proc/self/exe", j.NewHook},
	} {
		path := filepath.Join(dir, file.name)
		if err := copyBinary(ctx, file.src, path); err != nil {
			return err
		}
		if err := checkHookFile(ctx, path, file.hash); err != nil {
			return err
		}
	}
	if err := store.SyncDir(dir); err != nil {
		return err
	}
	return store.SyncDir(a.Home)
}

func checkHookDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return generationChanged()
	}
	return nil
}

func checkHookFile(ctx context.Context, path, hash string) error {
	info, err := upgradeFile(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0700 {
		return generationChanged()
	}
	got, err := fileDigestContext(ctx, path)
	if err != nil || got != hash {
		return errors.Join(err, generationChanged())
	}
	return nil
}

func (a *App) switchUpgradeHook(ctx context.Context, j upgradeJournal, previous bool) error {
	base := filepath.Join(a.Home, "installation")
	name, from, to := "new", j.OldHook, j.NewHook
	if previous {
		name, from, to = "old", to, from
	}
	if err := a.checkUpgradeLifecycle(ctx, base, to); err == nil {
		return nil
	}
	if from == to || from == "" || to == "" {
		return generationChanged()
	}
	if err := a.checkUpgradeLifecycle(ctx, base, from); err != nil {
		return err
	}
	dir := j.hookBackup(a.Home)
	if err := checkHookDir(dir); err != nil {
		return err
	}
	backup := filepath.Join(dir, name)
	if err := checkHookFile(ctx, backup, to); err != nil {
		return err
	}
	if err := os.Rename(backup, filepath.Join(base, "lazyclash")); err != nil {
		return err
	}
	if err := store.SyncDir(base); err != nil {
		return err
	}
	return store.SyncDir(dir)
}

func (a *App) cleanUpgradeHooks(j upgradeJournal) error {
	if j.OldHook == "" || j.OldHook == j.NewHook {
		return nil
	}
	dir := j.hookBackup(a.Home)
	if err := checkHookDir(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	err = removeVerifiedFiles(dir, removalIdentity(info), "", func(tree map[string]string) error {
		for name, kind := range tree {
			switch {
			case name == "." && kind == "directory":
			case name == "old" && kind == "file:"+j.OldHook:
			case name == "new" && kind == "file:"+j.NewHook:
			default:
				return generationChanged()
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return store.SyncDir(a.Home)
}
