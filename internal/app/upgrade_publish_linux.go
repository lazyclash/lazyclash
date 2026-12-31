package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

// Keep the old generation intact. A private journal pins both generations,
// the registration and the old history. Only the lifecycle client is
// replaced. The core, runtime data and subscription store stay in place.
type upgradeJournal struct {
	Previous                     previousInstance
	Service                      string
	Old, New                     string
	OldGuard, NewGuard           string
	OldStamp                     string
	Bind                         bool
	CoreSHA, OldHook, NewHook    string
	History                      json.RawMessage `json:",omitempty"`
	Receipt                      generationReceipt
	Active, Enabled, TUN, Revoke bool
	Phase                        string
	Checksum                     string
}

func (j upgradeJournal) encode() []byte {
	j.Checksum = ""
	payload, _ := json.Marshal(j)
	j.Checksum = digest(payload)
	raw, _ := json.Marshal(j)
	return raw
}

func (j upgradeJournal) identity() tun.Identity {
	return tun.Identity{Service: j.Service, Instance: j.Previous.ID}
}

func (j upgradeJournal) restart() bool {
	// systemd can reload the launcher while an ordinary proxy stays online.
	// A built-in supervisor would keep running the old management code.
	return j.Active && (j.TUN || j.Previous.Backend == service.BuiltinBackend)
}

func (j upgradeJournal) historyAfter() ([]byte, error) {
	var h generationHistory
	if j.History != nil {
		if json.Unmarshal(j.History, &h) != nil || !bytes.Equal(h.encodeIdentity(j.Previous, j.Service), j.History) || h.Entries == nil {
			return nil, generationChanged()
		}
	} else {
		h.Entries = make(map[string]generationReceipt)
	}
	// Only the newly created generation can acquire a new receipt.
	if j.Receipt.Stamp != "" {
		h.Entries[j.New] = j.Receipt
		h.Current = j.New
	} else if j.History == nil {
		return nil, nil
	}
	return h.encode(j.Previous.current(), j.Service), nil
}

func (j upgradeJournal) records() (previous, current []byte) {
	previous, _ = json.Marshal(j.Previous)
	current, _ = json.Marshal(j.Previous.current())
	return
}

func (j upgradeJournal) hookBackup(home string) string {
	return filepath.Join(home, ".upgrade-"+filepath.Base(j.New))
}

func (a *App) publishUpgrade(ctx context.Context, prev previousInstance, u upgradeSource) (result error) {
	if u.grant {
		id := tun.Identity{Instance: prev.ID, Service: a.Name}
		if _, err := id.PreviousClient(prev.Key); err != nil {
			return err
		}
	}
	base := filepath.Join(a.Home, "installation")
	next := u.old
	cfg := u.config.raw
	var err error
	if next.TUN {
		next.TUN = false
		ordinary, err := a.tunConfig(ctx, &next, cfg)
		if err != nil {
			return err
		}
		cfg, err = mihomo.DisableTUNForUpgrade(cfg, ordinary)
		if err != nil {
			return err
		}
	}
	if next.LifecycleSHA != "" {
		next.LifecycleSHA, err = fileDigestContext(ctx, "/proc/self/exe")
		if err != nil {
			return err
		}
	}
	tx, err := a.stageApply(u.config.target, next, cfg, nil)
	if err != nil {
		return err
	}
	defer tx.discard()
	if tx.OldGuard != u.guard {
		return generationChanged()
	}
	if u.old.TUN {
		bin, _, data := a.paths()
		if err := a.validateBinaryConfig(ctx, bin, filepath.Join(base, tx.New, "config.yaml"), data); err != nil {
			return err
		}
	}
	j := upgradeJournal{
		Previous: prev, Service: a.Name,
		Old: tx.Old, New: tx.New, OldGuard: tx.OldGuard, NewGuard: tx.NewGuard,
		OldStamp: u.stamp, Bind: u.bind,
		CoreSHA: u.old.BinarySHA, OldHook: u.old.LifecycleSHA, NewHook: next.LifecycleSHA,
		History: u.history, Receipt: tx.files.generationReceipt,
		Active: u.status.Active, Enabled: u.status.Enabled, TUN: u.old.TUN, Revoke: u.grant, Phase: "pending",
	}
	if err := a.stageHooks(ctx, j); err != nil {
		return err
	}
	journal := filepath.Join(a.Home, instanceUpgradeJournalName)
	raw := j.encode()
	if err := store.ReplaceWithLimit(journal, raw, nil, 0600, store.MaxReadSize); err != nil {
		if _, statErr := os.Lstat(journal); errors.Is(statErr, os.ErrNotExist) {
			return errors.Join(err, a.cleanUpgradeHooks(j))
		}
		tx.retain = true // The final directory sync may have failed.
		return err
	}
	tx.adoptJournal(instanceUpgradeJournalName, raw)
	defer func() {
		if result == nil {
			return
		}
		cleanup, cancel := cleanupContext()
		defer cancel()
		if err := a.recoverInstanceUpgrade(cleanup); err != nil {
			result = errors.Join(result, diag.New("diagnostic.instanceUpgrade.recovery", "Instance upgrade recovery could not finish. Keep the installation and its backup, check ownership and retry: %w", err))
		}
	}()
	state, err := a.checkUpgradeJournal(ctx, j, raw)
	if err != nil || !state.previous(j) {
		return errors.Join(err, generationChanged())
	}
	s, err := a.upgradeStatus(ctx, true, u.config.binary)
	if err != nil || !sameUpgradeProcess(s, u.status) {
		return errors.Join(err, generationChanged())
	}
	if j.restart() {
		if err := a.Service.Action(ctx, "stop"); err != nil {
			return err
		}
		stopped, err := a.upgradeStatus(ctx, true, u.config.binary)
		if err != nil || !serviceStopped(stopped) || stopped.State == "failed" {
			return errors.Join(err, generationChanged())
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.switchUpgradeHook(ctx, j, false); err != nil {
		return err
	}
	oldRecord, newRecord := j.records()
	if err := store.Replace(filepath.Join(base, service.InstanceFile), newRecord, oldRecord, 0600); err != nil {
		return err
	}
	if err := tx.publish(); err != nil {
		return err
	}
	history, err := j.historyAfter()
	if err != nil {
		return err
	}
	if history != nil {
		if err := store.ReplaceWithLimit(filepath.Join(base, generationHistoryFile), history, j.History, 0600, store.MaxReadSize); err != nil {
			return err
		}
	}
	if manager, ok := a.Service.(*service.Systemd); ok {
		if err := manager.SwitchLauncher(ctx, false); err != nil {
			return err
		}
	}
	if err := a.verifyUpgraded(ctx, j, u.status); err != nil {
		return err
	}
	if j.Bind {
		if err := store.Replace(a.userBindingPath(), []byte(a.Home), nil, 0600); err != nil {
			return err
		}
	}
	state, err = a.checkUpgradeJournal(ctx, j, raw)
	if err != nil || !state.published(j) {
		return errors.Join(err, generationChanged())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if j.Revoke {
		// A grant is never removed until the new proxy is known good. A
		// lost sudo reply is resolved by reading the administrator's receipt.
		j.Phase = "revoking"
		updated := j.encode()
		if err := store.Replace(journal, updated, raw, 0600); err != nil {
			return err
		}
		raw = updated
		if err := j.identity().RevokePrevious(ctx, prev.Key); err != nil {
			return err
		}
		if granted, err := j.identity().PreviousGrant(prev.Key); err != nil || granted {
			return errors.Join(err, generationChanged())
		}
		// A sudo prompt may have stayed open since the last verification.
		if _, err := a.checkUpgradeJournal(ctx, j, raw); err != nil {
			return err
		}
	}
	j.Phase = "committed"
	completed := j.encode()
	if err := store.Replace(journal, completed, raw, 0600); err != nil {
		return err
	}
	return a.finishUpgrade(j, completed)
}

func (a *App) verifyUpgraded(ctx context.Context, j upgradeJournal, initial service.Status) error {
	m, cfg, err := a.readCurrent(ctx)
	if err != nil {
		return err
	}
	if cfg.target != j.New || m.ID != j.Previous.ID || m.TUN || m.networkAdmin || m.BinarySHA != j.CoreSHA || m.LifecycleSHA != j.NewHook {
		return generationChanged()
	}
	base := filepath.Join(a.Home, "installation")
	if _, _, err := a.readGenerationHistory(base, j.Previous.current()); err != nil {
		return err
	}
	if err := a.checkUpgradeLifecycle(ctx, base, j.NewHook); err != nil {
		return err
	}
	status, err := a.upgradeStatus(ctx, false, cfg.binary)
	if err != nil {
		return err
	}
	if j.restart() {
		if !serviceStopped(status) {
			return generationChanged()
		}
		if err := a.Service.Action(ctx, "start"); err != nil {
			return err
		}
		if err := a.waitReady(ctx, m); err != nil {
			return err
		}
	} else if !sameUpgradeProcess(initial, status) {
		return generationChanged()
	} else if status.Active {
		if err := a.waitReadyFrom(ctx, m, status); err != nil {
			return err
		}
	}
	status, err = a.upgradeStatus(ctx, false, cfg.binary)
	if err != nil || status.Active != j.Active || status.Enabled != j.Enabled {
		return errors.Join(err, generationChanged())
	}
	return nil
}
