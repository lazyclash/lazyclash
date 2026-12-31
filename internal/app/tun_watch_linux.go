package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
)

func (a *App) startTUNWatch(owner tun.Owner, release *os.File) error {
	cmd := exec.Command("/proc/self/exe", "__service", "watch-tun", "--home", a.Home, "--service-name", a.Name)
	// Hot activation can come from a terminal or another systemd unit.
	// Detach from that terminal and bind to the verified core lifetime.
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.ExtraFiles = []*os.File{release}
	cmd.Env = append(os.Environ(), "LAZYCLASH_WATCH_PID="+strconv.Itoa(owner.PID),
		"LAZYCLASH_WATCH_START="+strconv.FormatUint(owner.StartTicks, 10))
	if err := cmd.Start(); err != nil {
		return err
	}
	// The TUI can outlive several on/off cycles. Reap each finished child.
	go func() { _ = cmd.Wait() }()
	return nil
}

func (a *App) watchTUN(ctx context.Context) error {
	pid, err := strconv.Atoi(os.Getenv("LAZYCLASH_WATCH_PID"))
	if err != nil || pid <= 1 {
		return errors.New("missing TUN monitor process identity")
	}
	start, err := strconv.ParseUint(os.Getenv("LAZYCLASH_WATCH_START"), 10, 64)
	if err != nil || start == 0 {
		return errors.New("missing TUN monitor process start time")
	}
	const releaseFD = 3
	syscall.CloseOnExec(releaseFD)
	release := os.NewFile(releaseFD, "TUN session")
	defer release.Close()
	id, err := a.lifecycleIdentity()
	if err != nil {
		return err
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil || status.PID != pid {
		return err
	}
	owner, err := tun.Current()
	if err != nil || owner.Instance != id || owner.Service != a.Name ||
		owner.UID != os.Geteuid() || owner.PID != pid || owner.StartTicks != start {
		return err
	}
	return tun.WatchNetwork(ctx, pid, release, func(ctx context.Context) error {
		// Never hold the namespace lock while waiting for a foreground edit.
		// If an edit completes first, evaluate the new device and policy.
		unlock, err := a.lockHome(ctx)
		if err != nil {
			return err
		}
		defer unlock()
		if pending, err := a.hasRecoveryJournal(); err != nil || pending {
			return err
		}
		current, err := tun.Current()
		if err != nil || current.Identity != owner.Identity || current.UID != owner.UID ||
			current.PID != pid || current.StartTicks != owner.StartTicks || current.Phase != tun.Active {
			return err
		}
		available, err := tun.UplinkIPv6Available(ctx, current.Index)
		if err != nil || available == current.IPv6 {
			return err
		}
		m, base, running, err := a.loadManaged(ctx)
		if err != nil || m.ID != id || !m.networkAdmin || running.PID != pid || running.Invocation != status.Invocation {
			return err
		}
		return a.adaptTUNFamily(ctx, m, base, running, !available)
	})
}

// A network change affects the running device only. Keep the generation
// pointer stable for open editors and use the same guarded reload and crash
// recovery as foreground changes. Never activate a dormant or unowned TUN.
func (a *App) adaptTUNFamily(ctx context.Context, m manifest, base deployedConfig, status service.Status, only bool) error {
	if !m.TUN || !status.Active || m.CoreSettings.IPv6 == "off" || m.Build == nil {
		return nil
	}
	if authored, err := a.authoredTUNIPv6(ctx, m); err != nil || authored {
		return err
	}
	client := a.controllerClient(m, status.PID)
	live, err := client.Configuration(ctx)
	alreadyIPv4Only := len(live.TUNConfig.Inet6Address) == 0
	if err != nil || !live.TUN || alreadyIPv4Only == only {
		return err
	}
	network, err := a.networkFor(m.ID, "", only)
	if err != nil {
		return err
	}
	m.changedFamily, m.tunIPv4Only = true, only
	payload, err := a.tunConfig(ctx, &m, base.raw)
	if err != nil {
		return err
	}
	cfg, err := mihomo.ReadTUNConfig(payload)
	if err != nil {
		return err
	}
	tx, err := a.stageApply(base.target, m, payload, nil)
	if err != nil {
		return err
	}
	defer tx.discard()
	tx.Active, tx.HotReload = true, true
	if err := tx.begin(); err != nil {
		return err
	}
	if err := network.Lock(ctx, status.PID, status.Invocation, cfg); err != nil {
		return errors.Join(err, tx.finishUnpublished())
	}
	if active, err := network.Active(ctx, status.PID, live.TUNConfig); err != nil || !active {
		network.Unlock()
		return errors.Join(err, tx.finishUnpublished())
	}
	if err := network.Prepare(ctx); err != nil {
		network.Unlock()
		return errors.Join(err, tx.finishUnpublished())
	}
	err = a.applyTUNReady(ctx, network, m, status, &tx.pending, &tx.raw, nil, payload)
	network.Unlock()
	if err == nil {
		// An omitted inet6-address permits native defaults. Verify the
		// actual family too, even though no specific prefix was requested.
		if actual, found := a.readTUNFamily(m.ID); !found || actual != only {
			err = errors.New("the active TUN did not switch address families")
		}
	}
	if err == nil {
		err = tx.finishUnpublished()
	}
	if err != nil {
		cleanup, cancel := cleanupContext()
		defer cancel()
		return errors.Join(err, tx.restore(cleanup))
	}
	return nil
}
