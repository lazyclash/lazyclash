package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

func (a *App) execCore(ctx context.Context) error {
	supervisor, builtin := a.Service.(*service.Builtin)
	if builtin {
		if err := service.AwaitCoreLaunch(); err != nil {
			return err
		}
		if err := a.verifyService(ctx); err != nil {
			return err
		}
	} else {
		manager, ok := a.Service.(*service.Systemd)
		if !ok || manager.ServiceScope() != service.User || os.Geteuid() == 0 {
			return errors.New("the core launcher requires a builtin or systemd user service")
		}
		status, err := a.verifiedProcess(ctx)
		if err != nil {
			return err
		}
		if status.PID != os.Getpid() {
			return errors.New("the core launcher is not the systemd main process")
		}
	}
	m, _, err := a.load()
	if err != nil {
		return err
	}
	// A crash can leave the owned socket name behind. Mihomo replaces an
	// unconnected socket, but must never unlink a live or unrelated endpoint.
	if _, err := a.inspectControlSocket(ctx, false); err != nil {
		return err
	}
	bin, config, data := a.paths()
	if m.networkAdmin {
		config = service.BootPath(filepath.Join(a.Home, "installation"))
	}
	if !builtin {
		return service.ExecSystemdUserCore(bin, config, data, m.networkAdmin)
	}
	uid, gid := os.Geteuid(), os.Getegid()
	if s := a.systemService(); s != nil {
		uid, gid, err = s.Identity()
		if err != nil {
			return err
		}
	}
	return service.ExecSupervisedCore(supervisor.ServiceScope(), uid, gid, bin, config, data, m.networkAdmin)
}

// Both managers call these hooks independently of an interactive client.
// They must not acquire the application lock held by a start/restart command.
func (a *App) ServiceLifecycle(ctx context.Context, action string) error {
	if action == "exec-core" {
		return a.execCore(ctx)
	}
	if err := a.requireService(); err != nil {
		return err
	}
	if (a.systemService() != nil) != (os.Geteuid() == 0) {
		return errors.New("service instance and execution identity differ")
	}
	if err := a.verifyService(ctx); err != nil {
		return err
	}
	if action == "watch-tun" {
		return a.watchTUN(ctx)
	}
	operation := os.Getenv("INVOCATION_ID")
	if action == "cleanup" {
		id, err := a.lifecycleIdentity()
		if err != nil {
			return err
		}
		if a.systemService() != nil {
			if err := trustedRootFile(filepath.Join(a.Home, "installation", "lazyclash")); err != nil {
				return err
			}
		}
		c, err := a.networkFor(id, operation, false)
		if err != nil {
			return err
		}
		completed := ""
		if os.Getenv("SERVICE_RESULT") == "success" && os.Getenv("EXIT_CODE") == "exited" && os.Getenv("EXIT_STATUS") == "0" {
			completed = operation
		}
		err = c.Cleanup(ctx, completed)
		var residual *tun.ResidualError
		if errors.As(err, &residual) {
			// The record is retained and reported by Current. Let both
			// managers restart in ordinary proxy mode. Permission changes
			// and removal still require Cleanup itself to succeed.
			return nil
		}
		return err
	}
	m, deployed, err := a.loadCurrent()
	if err != nil {
		return err
	}
	switch action {
	case "prepare":
		if err := a.checkControlSocket(ctx); err != nil {
			return err
		}
		bin, _, _ := a.paths()
		if !m.networkAdmin {
			if m.TUN {
				return errors.New("host-wide TUN requires new authorization")
			}
			return mihomo.SafeExecutable(bin)
		}
		if os.Geteuid() == 0 {
			if err := mihomo.SafeExecutable(bin); err != nil {
				return err
			}
		} else if err := a.tunApproval(m).Check(os.Geteuid()); err != nil {
			return err
		}
		if err := tun.CheckLaunch(); err != nil {
			return err
		}
		return a.writeBootConfig(ctx, m, deployed)
	case "ready":
		if !m.networkAdmin {
			return nil
		}
		status, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		uid, err := a.coreUID()
		if err != nil {
			return err
		}
		if err := a.waitBootAPI(ctx, m, status.PID); err != nil {
			return err
		}
		if err := tun.VerifyProcess(status.PID, uid, true); err != nil {
			return err
		}
		if m.TUN {
			// An occupied host or an unusable route must not take the
			// ordinary proxy down. Snapshot reports the saved policy and
			// reason separately, and the owner record fences lost replies.
			err = a.restoreSavedTUN(ctx, m, deployed, status)
			if err != nil {
				return a.saveTUNFailure(status.PID, deployed.target, err)
			}
		}
		return a.saveTUNFailure(status.PID, deployed.target, nil)
	default:
		return errors.New("invalid service lifecycle action")
	}
}

func (a *App) writeBootConfig(ctx context.Context, m manifest, deployed deployedConfig) error {
	data := deployed.raw
	if m.TUN {
		m.TUN = false
		var err error
		data, err = a.tunConfig(ctx, &m, deployed.raw)
		if err != nil {
			return err
		}
	}
	path := service.BootPath(filepath.Join(a.Home, "installation"))
	old, err := store.Read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := store.Replace(path, data, old, 0600); err != nil {
		return err
	}
	return a.systemFile(path, 0640)
}

// The Unix socket appears before the configured listeners. The first
// /configs response can be a zero value while Mihomo initializes.
func (a *App) waitBootAPI(ctx context.Context, m manifest, pid int) error {
	if pid <= 1 {
		return errors.New("missing managed Mihomo PID")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := a.controllerClient(m, pid)
	for {
		cfg, err := client.Configuration(ctx)
		if err == nil && cfg.TUN {
			return errors.New("unexpected TUN at ordinary proxy startup")
		}
		if err == nil && len(cfg.TUNConfig.Inet4Address) > 0 && a.listenersReady(ctx, m, pid) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("Mihomo proxy and API were not ready before TUN restoration: %w", errors.Join(err, ctx.Err()))
		case <-time.After(100 * time.Millisecond):
		}
	}
}
