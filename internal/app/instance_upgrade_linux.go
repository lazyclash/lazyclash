package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/process"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

// v0.1–v0.3 wrote this exact record, in this order, even for an ordinary
// proxy. It also formed part of the generation history checksum.
type previousInstance struct {
	ID      string `json:"id"`
	Key     string `json:"tun_key"`
	Backend string `json:"backend"`
}

func (p previousInstance) valid(backend string) bool {
	return service.ValidInstanceID(p.ID) && p.Backend == backend &&
		len(p.Key) == 48 && service.ValidInstanceID(p.Key[:24]) && service.ValidInstanceID(p.Key[24:])
}

func (p previousInstance) current() service.InstanceRecord {
	return service.InstanceRecord{ID: p.ID, Backend: p.Backend}
}

func (a *App) previousInstance() (previousInstance, bool, error) {
	path := filepath.Join(a.Home, "installation", service.InstanceFile)
	raw, err := store.Read(path)
	if errors.Is(err, os.ErrNotExist) {
		return previousInstance{}, false, nil
	}
	if err != nil {
		return previousInstance{}, false, err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return previousInstance{}, false, generationChanged()
	}
	if _, ok := fields["tun_key"]; !ok {
		return previousInstance{}, false, nil
	}
	var prev previousInstance
	if json.Unmarshal(raw, &prev) != nil || !prev.valid(a.backendName()) {
		return previousInstance{}, false, generationChanged()
	}
	expected, _ := json.Marshal(prev)
	if !bytes.Equal(raw, expected) {
		return previousInstance{}, false, generationChanged()
	}
	return prev, true, nil
}

func upgradeFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	st := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode()&(os.ModeSetuid|os.ModeSetgid|0022) != 0 || int(st.Uid) != os.Geteuid() || st.Nlink != 1 {
		return nil, generationChanged()
	}
	return info, nil
}

// UpgradeInstance runs in a foreground management client, before entering
// the TUI or executing a command. A service hook must never wait for this
// lock: it can be a child of the process performing the upgrade.
func (a *App) UpgradeInstance(ctx context.Context, confirm ConfirmInstanceUpgrade) error {
	if a.Service == nil {
		return nil
	}
	journal := filepath.Join(a.Home, instanceUpgradeJournalName)
	if _, err := os.Lstat(journal); errors.Is(err, os.ErrNotExist) {
		if _, ok, err := a.previousInstance(); err != nil {
			return previousInstallError(err)
		} else if !ok {
			return nil
		}
	} else if err != nil {
		return err
	}
	return a.withInstanceLocks(ctx, func(_ bool) error {
		if err := a.recoverInstanceUpgrade(ctx); err != nil {
			return diag.New("diagnostic.instanceUpgrade.recovery", "Instance upgrade recovery could not finish. Keep the installation and its backup, check ownership and retry: %w", err)
		}
		prev, ok, err := a.previousInstance()
		if err != nil {
			return previousInstallError(err)
		}
		if !ok {
			return nil
		}
		u, err := a.inspectUpgrade(ctx, prev)
		if err != nil {
			return previousInstallError(err)
		}
		if u.old.TUN || u.grant {
			if confirm == nil {
				return upgradeDeferred()
			}
			yes, err := confirm(ctx, u.grant)
			if err != nil {
				return errors.Join(upgradeDeferred(), err)
			}
			if !yes {
				return upgradeDeferred()
			}
			// A terminal can stay open while the service or its grant changes.
			fresh, err := a.inspectUpgrade(ctx, prev)
			if err != nil {
				return err
			}
			if fresh.config.target != u.config.target || fresh.guard != u.guard || fresh.stamp != u.stamp ||
				fresh.grant != u.grant || fresh.bind != u.bind || !sameUpgradeProcess(fresh.status, u.status) || !bytes.Equal(fresh.history, u.history) {
				return generationChanged()
			}
			u = fresh
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return a.publishUpgrade(ctx, prev, u)
	})
}

func previousInstallError(err error) error {
	return diag.New("diagnostic.instanceUpgrade.check", "Cannot verify the previous installation. Keep the original files and check this instance with the previous client: %w", err)
}

func upgradeDeferred() error {
	return diag.New("diagnostic.instanceUpgrade.deferred", "Previous TUN settings and permissions were kept. Run lazyclash in an interactive terminal to review the upgrade.")
}

type upgradeSource struct {
	old     manifest
	config  deployedConfig
	guard   string
	stamp   string
	bind    bool
	history []byte
	grant   bool
	status  service.Status
}

func sameUpgradeProcess(a, b service.Status) bool {
	return a.Active == b.Active && a.Enabled == b.Enabled && a.PID == b.PID && a.StartTimestampMonotonic == b.StartTimestampMonotonic &&
		a.Invocation == b.Invocation && a.SupervisorPID == b.SupervisorPID
}

func (a *App) upgradeStatus(ctx context.Context, previous bool, image os.FileInfo) (service.Status, error) {
	var s service.Status
	var err error
	if manager, ok := a.Service.(*service.Systemd); ok && previous {
		s, err = manager.InspectPrevious(ctx)
	} else {
		s, err = a.verifiedProcess(ctx)
	}
	if err != nil {
		return s, err
	}
	if !s.Active && !serviceStopped(s) {
		return s, generationChanged()
	}
	if s.Active && a.hasLiveListeners() && !process.RunsVerifiedExecutable(s.PID, filepath.Join(a.Home, "installation", "mihomo"), image) {
		return s, errors.New("the running process does not match the verified Mihomo image")
	}
	return s, nil
}

func (a *App) inspectUpgrade(ctx context.Context, prev previousInstance) (upgradeSource, error) {
	var u upgradeSource
	if pending, err := a.hasRecoveryJournal(); err != nil || pending {
		return u, errors.Join(err, errors.New("finish the previous management transaction before upgrading"))
	}
	base := filepath.Join(a.Home, "installation")
	if err := a.checkUpgradeOwner(base); err != nil {
		return u, err
	}
	record, ok, err := a.previousInstance()
	if err != nil || !ok || record != prev {
		return u, errors.Join(err, generationChanged())
	}
	m, cfg, err := a.readCurrent(ctx)
	if err != nil {
		return u, err
	}
	if m.ID != prev.ID || m.networkAdmin {
		return u, generationChanged()
	}
	if err := a.checkUpgradeLifecycle(ctx, base, m.LifecycleSHA); err != nil {
		return u, err
	}
	guard, err := guardGenerationTree(filepath.Join(base, cfg.target), m, cfg.manifestSHA)
	if err != nil {
		return u, err
	}
	history, old, err := readHistory(base, func(h generationHistory) []byte { return h.encodeIdentity(prev, a.Name) })
	if err != nil {
		return u, err
	}
	stamp := generationStamp(filepath.Join(base, cfg.target), m.ID, cfg.target)
	if stamp == "" {
		return u, generationChanged()
	}
	if receipt, found := history.Entries[cfg.target]; found && (receipt.Guard != guard || receipt.Stamp != stamp) {
		return u, generationChanged()
	}
	s, err := a.upgradeStatus(ctx, true, cfg.binary)
	if err != nil {
		return u, err
	}
	grant, err := (tun.Identity{Service: a.Name, Instance: m.ID}).PreviousGrant(prev.Key)
	if err != nil {
		return u, err
	}
	if s.Active && m.TUN && os.Geteuid() != 0 && !grant {
		return u, errors.New("cannot verify the active user TUN grant")
	}
	if a.userBinding != "" {
		registered, err := a.registeredUserHome()
		if err != nil {
			return u, err
		}
		u.bind = registered == ""
	}
	u.old, u.config, u.guard, u.stamp = m, cfg, guard, stamp
	u.history, u.grant, u.status = old, grant, s
	return u, nil
}

func (a *App) checkUpgradeOwner(base string) error {
	for _, dir := range []string{a.Home, base, filepath.Join(base, "generations")} {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || info.Mode().Perm()&0022 != 0 {
			return generationChanged()
		}
	}
	info, err := upgradeFile(filepath.Join(base, service.InstanceFile))
	if err != nil || info.Mode().Perm() != 0600 {
		return errors.Join(err, generationChanged())
	}
	bin := filepath.Join(base, "mihomo")
	if _, err := upgradeFile(bin); err != nil {
		return err
	}
	return mihomo.SafeExecutable(bin)
}

func (a *App) checkUpgradeLifecycle(ctx context.Context, base, expected string) error {
	path := filepath.Join(base, "lazyclash")
	_, systemd := a.Service.(*service.Systemd)
	if expected == "" && !systemd && a.systemService() == nil {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			return generationChanged()
		}
		return nil
	}
	if _, err := upgradeFile(path); err != nil {
		return err
	}
	if err := mihomo.SafeExecutable(path); err != nil {
		return err
	}
	got, err := fileDigestContext(ctx, path)
	if err != nil || got != expected {
		return errors.Join(err, generationChanged())
	}
	return nil
}
