package app

import (
	"context"
	"errors"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

func (a *App) terminalEndpoint(port int) shellproxy.Endpoint {
	return shellproxy.Endpoint{Namespace: a.proxyNamespace(), Host: proxy.Host, Port: port}
}

// StartTerminalSubshell is called only after the TUI releases the terminal.
func (a *App) StartTerminalSubshell(ctx context.Context, revision uint64) error {
	m, err := shellproxy.New()
	if err != nil {
		return err
	}
	return m.StartSubshell(ctx, a.proxyNamespace(), revision)
}

// StartTemporaryBash runs after terminal restoration. Re-probe under the
// instance lock instead of passing an address or credentials through the UI.
func (a *App) StartTemporaryBash(ctx context.Context) error {
	m, err := shellproxy.New()
	if err != nil {
		return err
	}
	return a.locked(ctx, func() error {
		endpoint, err := a.terminalEndpointLocked(ctx, false)
		if err != nil {
			return err
		}
		return m.StartTemporaryBash(ctx, endpoint)
	})
}

func (a *App) terminalProxyStatus() shellproxy.Status {
	m, err := shellproxy.New()
	if err != nil {
		return shellproxy.Status{State: "unsupported", Detail: err.Error()}
	}
	s, err := m.Current()
	if err != nil {
		s.Detail, s.Diagnostic = err.Error(), err
		s.State = "error"
		if errors.Is(err, shellproxy.ErrInstallPending) {
			s.State = "incomplete" // Enabling can resume this interrupted installation.
		}
	}
	return s
}

// SetTerminalProxy saves intent without changing the core's lifecycle.
func (a *App) SetTerminalProxy(ctx context.Context, enabled bool) error {
	if enabled {
		return a.enableTerminalProxy(ctx, false)
	}
	_, err := a.disableTerminalProxy(ctx, false)
	return err
}

// DisableTerminalProxy handles an explicit CLI off, even for a loaded shell
// that is already off. The result tells the caller whether a hook can act.
func (a *App) DisableTerminalProxy(ctx context.Context) (bool, error) {
	return a.disableTerminalProxy(ctx, true)
}

func (a *App) disableTerminalProxy(ctx context.Context, explicit bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m, err := shellproxy.New()
	if err != nil {
		return false, err
	}
	s, err := m.Current()
	if err != nil {
		return false, err
	}
	if s.State == "unsupported" {
		return false, diag.New("diagnostic.shell.interactive", "Terminal proxy requires an interactive Bash, Zsh or Fish session on Linux")
	}
	// Turning a pending TUI switch back off revokes the request. Only an
	// acknowledged takeover permits the TUI to clear customized addresses.
	if !explicit && !s.Managed {
		return s.Loaded, m.CancelEnable(a.terminalEndpoint(0))
	}
	return s.Loaded, m.Set(false, a.terminalEndpoint(0))
}

// EnsureTerminalProxy starts a stopped core if necessary. Only the calling
// shell's hook can apply the request when the prompt returns.
func (a *App) EnsureTerminalProxy(ctx context.Context) (shellproxy.Status, error) {
	if err := a.enableTerminalProxy(ctx, true); err != nil {
		return shellproxy.Status{}, err
	}
	return a.terminalProxyStatus(), nil
}

func (a *App) enableTerminalProxy(ctx context.Context, startIfStopped bool) error {
	m, err := shellproxy.New()
	if err != nil {
		return err
	}
	s, err := m.Current()
	// An interrupted startup-file transaction can be resumed by the next enable.
	if err != nil && !errors.Is(err, shellproxy.ErrInstallPending) {
		return err
	}
	if s.State == "unsupported" {
		if s.CanStartBash {
			return diag.New("diagnostic.shell.temporary", "This shell cannot switch the proxy automatically. Run lazyclash, turn on Terminal Proxy and choose Enable now to open Bash with the proxy enabled.")
		}
		return diag.New("diagnostic.shell.interactive", "Terminal proxy requires an interactive Bash, Zsh or Fish session on Linux")
	}
	if startIfStopped && !s.Loaded && s.Diagnostic != nil {
		return s.Diagnostic
	}
	if s.State == "outdated" || errors.Is(s.Diagnostic, shellproxy.ErrInstallPending) || !s.Installed && !s.Loaded {
		// Check the endpoint before editing startup files. A concurrent stop
		// during installation must win, so only the first check may start it.
		if err := a.locked(ctx, func() error {
			_, err := a.terminalEndpointLocked(ctx, startIfStopped)
			return err
		}); err != nil {
			return err
		}
		if err := m.Install(s.Shell); err != nil {
			return err
		}
		startIfStopped = false
	}
	return a.locked(ctx, func() error {
		endpoint, err := a.terminalEndpointLocked(ctx, startIfStopped)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.Set(true, endpoint)
	})
}

func (a *App) startTerminalCoreLocked(ctx context.Context, m manifest, status service.Status) error {
	if status.State == "activating" {
		return a.waitReady(ctx, m)
	}
	if !serviceStopped(status) {
		return diag.New("diagnostic.runtime.serviceChanging", "service is changing state; wait before starting or restarting it")
	}
	settings := manifestSettings(m)
	if settings.MixedPort == 0 {
		return diag.New("diagnostic.settings.mixedDisabled", "enable a mixed proxy port before exporting shell proxy settings")
	}
	if settings.LoopbackMixedPort() == 0 {
		return terminalLoopbackUnavailable()
	}
	finish := a.beginProxyChange(proxyCoreScope)
	defer finish()
	return a.startOrRestartLocked(ctx, "start")
}

// Inspect and probe under the same lock. A live core with a failed probe must
// never be restarted. Only an explicit enable may start a stopped core.
func (a *App) terminalEndpointLocked(ctx context.Context, startIfStopped bool) (shellproxy.Endpoint, error) {
	m, status, err := a.proxyCoreLocked(ctx)
	if startIfStopped && a.installationAbsent(err) {
		return shellproxy.Endpoint{}, diag.New("diagnostic.runtime.notInstalled", "Mihomo is not installed")
	}
	if err != nil {
		return shellproxy.Endpoint{}, err
	}
	if startIfStopped && !status.Active {
		if err := a.startTerminalCoreLocked(ctx, m, status); err != nil {
			return shellproxy.Endpoint{}, err
		}
		// Starting can publish a new generation. Verify its actual listener.
		return a.terminalEndpointLocked(ctx, false)
	}
	return a.observedTerminalEndpointLocked(ctx, m, status)
}

func (a *App) observedTerminalEndpointLocked(ctx context.Context, m manifest, status service.Status) (shellproxy.Endpoint, error) {
	port, err := a.liveLoopbackPort(ctx, m, status, false)
	if err != nil {
		return shellproxy.Endpoint{}, err
	}
	return a.configuredTerminalEndpointLocked(ctx, port, m.proxyUsers)
}

func (a *App) configuredTerminalEndpointLocked(ctx context.Context, port int, users []string) (shellproxy.Endpoint, error) {
	saved, _, err := prefs.Read(a.SettingsDir)
	if err != nil {
		return shellproxy.Endpoint{}, err
	}
	return a.probeTerminalEndpoint(ctx, port, users, saved.BypassRules.For(proxy.TerminalBypass))
}

func (a *App) probeTerminalEndpoint(ctx context.Context, port int, users []string, bypass string) (shellproxy.Endpoint, error) {
	endpoint := a.terminalEndpoint(port)
	endpoint.Bypass = bypass
	if port == 0 {
		return endpoint, nil
	}
	err := a.probeProxy(ctx, port)
	if errors.Is(err, errTerminalAuthRequired) {
		if user := mihomo.FirstProxyUser(users); user != nil {
			_, config, _ := a.paths()
			endpoint.UseCredentials(config, user)
			return endpoint, nil
		}
	}
	return endpoint, err
}

func publishTerminalEndpoint(ctx context.Context, endpoint shellproxy.Endpoint) error {
	m, err := shellproxy.New()
	if err != nil {
		return err
	}
	return m.PublishEndpoint(ctx, endpoint)
}

type TerminalIntegrationResult struct {
	Status shellproxy.Status
	// The CLI starts the cleanup worker after the TUI releases the terminal.
	RemovalSession string
}

// ManageTerminalIntegration works even with a stopped core. Read the startup
// state again after a failed write as well, so a retry uses the current files.
func (a *App) ManageTerminalIntegration(ctx context.Context, shell string, action shellproxy.IntegrationAction) (TerminalIntegrationResult, error) {
	if err := ctx.Err(); err != nil {
		return TerminalIntegrationResult{}, err
	}
	manager, err := shellproxy.New()
	if err != nil {
		return TerminalIntegrationResult{}, err
	}
	id, err := manager.ManageCurrent(shell, action)
	return TerminalIntegrationResult{Status: a.terminalProxyStatus(), RemovalSession: id}, err
}

func prepareTerminalIntegration(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manager, err := shellproxy.New()
	if err != nil {
		return err
	}
	s, err := manager.Current()
	if err != nil {
		return err
	}
	if s.State != "unsupported" {
		return manager.Install(s.Shell)
	}
	return nil
}

// SaveTerminalDefault changes future attachments only. Preferences are shared
// across instances, so recheck the edited value under the preferences lock.
func (a *App) SaveTerminalDefault(ctx context.Context, original, enabled bool) error {
	if original == enabled {
		return nil
	}
	return prefs.EditFile(ctx, a.SettingsDir, func(p *prefs.Values) (bool, error) {
		if p.TerminalDefault != original {
			return false, diag.New("network.terminalConfig.defaultChanged", "The new-terminal preference changed while editing. Reopen these settings.")
		}
		if enabled {
			if err := prepareTerminalIntegration(ctx); err != nil {
				return false, err
			}
		}
		p.TerminalDefault = enabled
		return true, nil
	})
}

// The preferences file is atomically replaced. There is no need to inspect
// the core's journal or wait for a running management operation on startup.
func (a *App) TerminalDefaultNamespace(ctx context.Context) string {
	saved, err := a.ReadPreferences(ctx)
	if err != nil || !saved.TerminalDefault {
		return ""
	}
	return a.proxyNamespace()
}

// ResolveTerminalDefault observes the live endpoint before a waiting shell takes over.
func (a *App) ResolveTerminalDefault(ctx context.Context, m *shellproxy.Manager) error {
	// A prompt must yield to management operations and must never run their recovery.
	if a.systemService() != nil {
		if err := trustedRootAncestors(a.Home); err != nil {
			return err
		}
	}
	unlock, err := store.TryReadLock(ctx, a.Home)
	if err != nil {
		return err
	}
	defer unlock()
	pending, err := a.hasRecoveryJournal()
	if err != nil {
		return err
	}
	if pending {
		return errors.New("terminal proxy is waiting for installation recovery")
	}
	// Avoid hashing a stopped core at every prompt. Check the owned process
	// without querying login policy, before doing the full file verification.
	status, err := a.terminalProcess(ctx)
	if err != nil {
		return err
	}
	if !status.Active || serviceChanging(status) {
		return errors.New("terminal proxy is waiting for the core")
	}
	filesCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	mf, _, err := a.readCurrent(filesCtx)
	cancel()
	if err != nil {
		return err
	}
	// Do not spend the short listener probe deadline on file verification.
	ctx, stop := context.WithTimeout(ctx, 250*time.Millisecond)
	defer stop()
	endpoint, err := a.observedTerminalEndpointLocked(ctx, mf, status)
	if err != nil {
		return err
	}
	return m.ResolveDefault(ctx, endpoint)
}

func (a *App) terminalProcess(ctx context.Context) (service.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if manager, ok := a.Service.(*service.Systemd); ok {
		bin, config, data := a.paths()
		return manager.InspectOwnedProcess(ctx, bin, config, data)
	}
	return a.verifiedProcess(ctx)
}
