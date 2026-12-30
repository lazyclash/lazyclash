package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// A journal is evidence of intent, not permission to replace arbitrary
// files. Every input must still have one of its two recorded values.
type upgradeSnapshot struct {
	target                                     string
	image                                      os.FileInfo
	recordChanged, historyChanged, hookChanged bool
	bound                                      bool
}

func (s upgradeSnapshot) previous(j upgradeJournal) bool {
	return s.target == j.Old && !s.recordChanged && !s.historyChanged && !s.hookChanged && !s.bound
}

func (s upgradeSnapshot) published(j upgradeJournal) bool {
	writesHistory := j.History != nil || j.Receipt.Stamp != ""
	return s.target == j.New && s.recordChanged && s.bound == j.Bind &&
		s.hookChanged == (j.OldHook != j.NewHook) && s.historyChanged == writesHistory
}

func readPrivateUpgradeFile(path string) ([]byte, error) {
	info, err := upgradeFile(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm() != 0600 {
		return nil, generationChanged()
	}
	return store.ReadObserved(path, info, store.MaxReadSize)
}

func upgradeFileChanged(path string, old, next []byte) (bool, error) {
	actual, err := readPrivateUpgradeFile(path)
	if errors.Is(err, os.ErrNotExist) && old == nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if bytes.Equal(actual, old) {
		return false, nil
	}
	if bytes.Equal(actual, next) {
		return true, nil
	}
	return false, generationChanged()
}

func (a *App) checkUpgradeJournal(ctx context.Context, j upgradeJournal, raw []byte) (upgradeSnapshot, error) {
	var s upgradeSnapshot
	if j.Service != a.Name || !j.Previous.valid(a.backendName()) || !bytes.Equal(raw, j.encode()) ||
		!generationName.MatchString(j.Old) || !generationName.MatchString(j.New) || j.Old == j.New ||
		(j.Phase != "pending" && j.Phase != "committed" && !(j.Phase == "revoking" && j.Revoke)) ||
		(j.OldHook == "") != (j.NewHook == "") || j.NewGuard != j.Receipt.Guard || (j.Revoke && os.Geteuid() == 0) {
		return s, generationChanged()
	}
	if other, err := a.hasRecoveryJournalExcept(instanceUpgradeJournalName); err != nil || other {
		return s, errors.Join(err, generationChanged())
	}
	actual, err := readPrivateUpgradeFile(filepath.Join(a.Home, instanceUpgradeJournalName))
	if err != nil || !bytes.Equal(actual, raw) {
		return s, errors.Join(err, generationChanged())
	}
	base := filepath.Join(a.Home, "installation")
	if err := a.checkUpgradeOwner(base); err != nil {
		return s, err
	}
	if j.Bind {
		if a.userBinding == "" {
			return s, generationChanged()
		}
		s.bound, err = upgradeFileChanged(a.userBindingPath(), nil, []byte(a.Home))
		if err != nil {
			return s, err
		}
	}
	s.target, err = os.Readlink(filepath.Join(base, "current"))
	if err != nil || (s.target != j.Old && s.target != j.New) {
		return s, errors.Join(err, generationChanged())
	}
	old, next := j.records()
	s.recordChanged, err = upgradeFileChanged(filepath.Join(base, service.InstanceFile), old, next)
	if err != nil {
		return s, err
	}
	history, err := j.historyAfter()
	if err != nil {
		return s, err
	}
	s.historyChanged, err = upgradeFileChanged(filepath.Join(base, generationHistoryFile), j.History, history)
	if err != nil {
		return s, err
	}
	for _, g := range []struct {
		target, guard, hook string
		tun                 bool
	}{
		{j.Old, j.OldGuard, j.OldHook, j.TUN}, {j.New, j.NewGuard, j.NewHook, false},
	} {
		dir := filepath.Join(base, g.target)
		guard, err := a.generationGuard(g.target)
		if err != nil || guard != g.guard {
			return s, errors.Join(err, generationChanged())
		}
		stamp := generationStamp(dir, j.Previous.ID, g.target)
		if stamp == "" || (g.target == j.Old && stamp != j.OldStamp) ||
			(g.target == j.New && j.Receipt.Stamp != "" && stamp != j.Receipt.Stamp) {
			return s, generationChanged()
		}
		data, err := store.Read(filepath.Join(dir, "manifest.json"))
		var m manifest
		if err != nil || json.Unmarshal(data, &m) != nil || m.ID != j.Previous.ID || m.Service != j.Service ||
			m.Backend != j.Previous.Backend || m.BinarySHA != j.CoreSHA || m.LifecycleSHA != g.hook || m.TUN != g.tun {
			return s, errors.Join(err, generationChanged())
		}
	}
	s.image, err = (manifest{BinarySHA: j.CoreSHA}).checkCoreDigest(ctx, filepath.Join(base, "mihomo"))
	if err != nil {
		return s, err
	}
	if err := a.checkUpgradeLifecycle(ctx, base, j.OldHook); err != nil {
		if err := a.checkUpgradeLifecycle(ctx, base, j.NewHook); err != nil {
			return s, err
		}
		s.hookChanged = true
	}
	if j.Phase != "pending" && !s.published(j) {
		return s, generationChanged()
	}
	return s, nil
}

func (a *App) recoverInstanceUpgrade(ctx context.Context) error {
	path := filepath.Join(a.Home, instanceUpgradeJournalName)
	raw, err := readPrivateUpgradeFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var j upgradeJournal
	if json.Unmarshal(raw, &j) != nil {
		return generationChanged()
	}
	s, err := a.checkUpgradeJournal(ctx, j, raw)
	if err != nil {
		return err
	}
	present, err := j.identity().PreviousGrant(j.Previous.Key)
	if err != nil {
		return err
	}
	// The old helper can complete even if its caller loses the reply.
	// Never recreate a grant or ask for sudo during crash recovery.
	if j.Phase == "committed" || j.Phase == "revoking" && !present {
		if present {
			return generationChanged()
		}
		if _, _, err := a.readCurrent(ctx); err != nil {
			return err
		}
		if _, err := a.upgradeStatus(ctx, false, s.image); err != nil {
			return err
		}
		return a.finishUpgrade(j, raw)
	}
	if present != j.Revoke {
		return generationChanged()
	}
	if j.Phase == "revoking" {
		j.Phase = "pending"
		pending := j.encode()
		if err := store.Replace(path, pending, raw, 0600); err != nil {
			return err
		}
		raw = pending
	}
	return a.rollbackUpgrade(ctx, j, raw, s)
}

func (a *App) rollbackUpgrade(ctx context.Context, j upgradeJournal, raw []byte, s upgradeSnapshot) error {
	base := filepath.Join(a.Home, "installation")
	if s.hookChanged {
		dir := j.hookBackup(a.Home)
		if err := checkHookDir(dir); err != nil {
			return err
		}
		if err := checkHookFile(ctx, filepath.Join(dir, "old"), j.OldHook); err != nil {
			return err
		}
	}
	// A running candidate must finish its own stop hooks before its
	// launcher changes. A crash during daemon-reload is the exception:
	// restore the known unit before trusting any process information.
	manager, _ := a.Service.(*service.Systemd)
	previous := s.target == j.Old
	status, err := a.upgradeStatus(ctx, previous, s.image)
	if err != nil && manager != nil {
		if err := manager.SwitchLauncher(ctx, true); err != nil {
			return err
		}
		previous = true
		status, err = a.upgradeStatus(ctx, true, s.image)
	}
	if err != nil {
		return err
	}
	if status.Enabled != j.Enabled || status.Active && !j.Active {
		return generationChanged()
	}
	if s.target == j.New && j.restart() && status.Active {
		if err := a.Service.Action(ctx, "stop"); err != nil {
			return err
		}
		status, err = a.upgradeStatus(ctx, previous, s.image)
		if err != nil || !serviceStopped(status) {
			return errors.Join(err, generationChanged())
		}
	}
	if _, err := readRecoveryJournal(filepath.Join(a.Home, instanceUpgradeJournalName), raw); err != nil {
		return err
	}
	if err := a.checkGenerationOwner(s.target, instanceUpgradeJournalName); err != nil {
		return err
	}
	if !previous && manager != nil {
		if err := manager.SwitchLauncher(ctx, true); err != nil {
			return err
		}
	}
	if s.historyChanged {
		path := filepath.Join(base, generationHistoryFile)
		next, err := j.historyAfter()
		if err != nil {
			return err
		}
		if j.History == nil {
			err = store.Remove(path, next)
		} else {
			err = store.Replace(path, j.History, next, 0600)
		}
		if err != nil {
			return err
		}
	}
	if s.target == j.New {
		if err := store.Switch(filepath.Join(base, "current"), j.Old, j.New); err != nil {
			return err
		}
	}
	if s.recordChanged {
		old, next := j.records()
		if err := store.Replace(filepath.Join(base, service.InstanceFile), old, next, 0600); err != nil {
			return err
		}
	}
	if err := a.switchUpgradeHook(ctx, j, true); err != nil {
		return err
	}
	m, cfg, err := a.readCurrent(ctx)
	if err != nil || cfg.target != j.Old || m.ID != j.Previous.ID {
		return errors.Join(err, generationChanged())
	}
	if j.Active && serviceStopped(status) {
		if b, ok := a.Service.(*service.Builtin); ok && j.TUN && j.Revoke {
			err = b.RestoreUserTUN(ctx, j.Previous.Key)
		} else {
			err = a.Service.Action(ctx, "start")
		}
		if err != nil {
			return err
		}
		if err := a.waitReady(ctx, m); err != nil {
			return err
		}
	}
	status, err = a.upgradeStatus(ctx, true, cfg.binary)
	if err != nil || status.Active != j.Active || status.Enabled != j.Enabled {
		return errors.Join(err, generationChanged())
	}
	if s.bound {
		if err := a.releaseUserInstance(); err != nil {
			return err
		}
	}
	restored, err := a.checkUpgradeJournal(ctx, j, raw)
	if err != nil || !restored.previous(j) {
		return errors.Join(err, generationChanged())
	}
	dir := filepath.Join(base, j.New)
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := a.finishUpgrade(j, raw); err != nil {
		return err
	}
	// Once the old state is durable the candidate is disposable. It must
	// never be removed before retiring the journal that references it.
	return removeVerifiedFiles(dir, removalIdentity(info), "", func(tree map[string]string) error {
		if generationTreeDigest(tree) != j.NewGuard {
			return generationChanged()
		}
		return a.checkGenerationOwner(j.Old, "")
	})
}

func (a *App) finishUpgrade(j upgradeJournal, raw []byte) error {
	if _, err := readRecoveryJournal(filepath.Join(a.Home, instanceUpgradeJournalName), raw); err != nil {
		return err
	}
	if err := a.cleanUpgradeHooks(j); err != nil {
		return err
	}
	return store.Remove(filepath.Join(a.Home, instanceUpgradeJournalName), raw)
}
