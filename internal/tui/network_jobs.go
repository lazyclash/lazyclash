package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

type networkMsg struct {
	tun                app.TUNEditor
	id                 uint64
	kind               string
	coreReview         *app.CoreRestartConfirmation
	settings           app.RuntimeSettings
	auth               app.ProxyAuthSettings
	passwords          map[string]string
	secret, generation string
	savedBypass        proxy.BypassRules
	terminalDefault    bool
	integration        app.TerminalIntegrationResult
	integrationAction  shellproxy.IntegrationAction
	plan               app.RuntimeSettingsPlan
	result             app.RuntimeSettingsResult
	err                error
	saveOutcome
}

func (m *Model) savedSettingsCurrent(generation string) bool {
	if !m.snapshot.Installed || m.snapshotStale || generation != m.snapshot.Generation {
		return false
	}
	// A ready heartbeat can report a hot reload before the full settings
	// refresh, which waits for foreground reads. A restart alone is harmless.
	observed := m.runtime.source.Generation
	return observed == "" || observed == generation || !m.runtime.listsObsolete(&m.snapshot)
}

func (m *Model) loadNetwork() tea.Cmd {
	p, s := &m.network, &m.snapshot
	generation, settings := s.Generation, s.RuntimeSettings
	current := m.snapshotReady && s.ConfigReady && m.snapshotReadError == nil && generation != "" && m.savedSettingsCurrent(generation)
	switch p.Kind {
	case "tun":
		if editor := s.TUNEditor; current && editor != nil && editor.Generation == generation {
			return m.showNetworkEditor(networkMsg{tun: *editor})
		}
	case "proxy", "rules", "lan":
		if current {
			return m.showNetworkEditor(networkMsg{settings: settings, generation: generation})
		}
	}

	// Keep the page (or the previous error on retry) visible during short
	// reads. Credentials are read only on demand, never from a snapshot.
	ctx := m.newJob("ports-load")
	id, backend, kind := m.id, m.backend, p.Kind
	if p.Step != "load-error" {
		p.Step = "opening"
	}
	return m.readSettings(func() tea.Msg {
		result := networkMsg{id: id, kind: "load", settings: settings, generation: generation}
		switch kind {
		case "tun":
			result.tun, result.err = backend.(tunSettingsBackend).GetTUNSettings(ctx)
		case "auth":
			result.auth, result.passwords, result.err = backend.GetProxyAuthEditor(ctx, settings, generation)
		default:
			if !current {
				result.settings, result.err = backend.GetRuntimeSettings(ctx)
			}
			if kind == "control" && result.err == nil {
				result.secret, result.err = backend.GetControllerSecret(ctx, result.settings, generation)
			}
		}
		return result
	})
}

func (m *Model) showNetworkEditor(msg networkMsg) tea.Cmd {
	p := &m.network
	generation := msg.generation
	if p.Kind == "tun" {
		generation = msg.tun.Generation
	}
	if !m.savedSettingsCurrent(generation) || p.Kind == "tun" && generation == "" {
		p.Step, p.Focus, p.Problem = "load-error", "ports.retry", m.tr("diagnostic.settings.editChanged")
		return nil
	}
	p.Step, p.Problem, p.Reveal = "edit", "", true
	switch p.Kind {
	case "tun":
		p.InitTUN(msg.tun)
	case "auth":
		p.InitAuth(msg.auth, msg.passwords)
		p.Access.Generation = generation
	default:
		p.Current = msg.settings
		m.networkEditor().LoadAccess(generation, msg.secret)
	}
	p.CheckLoadedAreas(m.locale)
	if p.Kind == "lan" && p.Step == "edit" && m.snapshot.Service.Active {
		return m.networkEditor().LoadBindAddresses(m.ctx, m.backend.BindAddressOptions)
	}
	return nil
}

func (m *Model) prepareNetwork() tea.Cmd {
	p := &m.network
	if !p.Open || p.Step != "edit" || m.busy || m.quitting {
		return nil
	}
	if p.Core != nil {
		return m.saveCoreEditor()
	}
	backend := m.backend
	if p.Kind == "bypass" {
		return m.saveBypass()
	}
	if p.Kind == "terminal" {
		return m.saveTerminalDefault()
	}
	if !p.EditingAccess() {
		return nil
	}
	if p.Kind == "auth" {
		prefixes, err := m.network.AuthPrefixes()
		if err != nil {
			p.Access.Sections[network.AuthBypassID] = true
			p.Focus, p.Reveal = network.SkipAuthPrefixesID, true
			return nil
		}
		if !m.network.AuthChanged(prefixes) {
			return nil
		}
		users, valid := m.networkEditor().AuthUsers()
		if !valid {
			return nil
		}
		original := p.Access.Auth.Current
		return m.checkNetwork(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
			return backend.PrepareProxyAuthRules(ctx, original, users, prefixes)
		})
	}
	settings, valid := m.networkEditor().AccessProposal()
	if !valid || settings == p.Current {
		return nil
	}
	original := p.Current
	if p.Kind == "proxy" || p.Kind == "lan" || p.Kind == "rules" {
		return m.saveListenerEdit(original, settings)
	}
	return m.checkNetwork(func(ctx context.Context) (app.RuntimeSettingsPlan, error) {
		return backend.PrepareRuntimeSettingsEdit(ctx, original, settings)
	})
}

// The application can commit ordinary edits immediately. Treat the
// whole job as a write so quitting waits for a possible rollback.
func (m *Model) saveListenerEdit(original, settings app.RuntimeSettings) tea.Cmd {
	ctx := m.newJob("ports-apply")
	id, backend := m.id, m.backend
	m.network.BeginApply()
	m.message = m.tr("ports.applying_message")
	return tea.Batch(func() tea.Msg {
		plan, result, err := backend.SaveRuntimeSettingsEdit(ctx, original, settings)
		if result == nil {
			return networkMsg{id: id, kind: "listener-check", plan: plan, err: err}
		}
		return networkApplyResult(ctx, id, backend, *result, err)
	}, m.spinner.Tick)
}

func (m *Model) checkNetwork(prepare func(context.Context) (app.RuntimeSettingsPlan, error)) tea.Cmd {
	ctx := m.newJob("ports-prepare")
	id := m.id
	m.network.BeginCheck()
	m.message = m.tr("ports.checking_message")
	return tea.Batch(func() tea.Msg {
		plan, err := prepare(ctx)
		return networkMsg{id: id, kind: "prepare", plan: plan, err: err}
	}, m.spinner.Tick)
}

func (m *Model) applyNetwork() tea.Cmd {
	if m.busy || (m.network.Step != "review" && m.network.Step != "preparing") {
		return nil
	}
	ctx := m.newJob("ports-apply")
	m.message = m.tr("ports.applying_message")
	return tea.Batch(applyNetworkCommand(&m.network, ctx, m.id, m.backend), m.spinner.Tick)
}

type settingsApplier interface {
	snapshotReader
	ApplyRuntimeSettings(context.Context, app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error)
}

// Capture the reviewed values on the UI thread. The command must not
// read the live draft after it has been scheduled.
func applyNetworkCommand(p *network.Model, ctx context.Context, id uint64, backend settingsApplier) tea.Cmd {
	plan := p.Plan
	p.BeginApply()
	return func() tea.Msg {
		result, err := backend.ApplyRuntimeSettings(ctx, plan)
		return networkApplyResult(ctx, id, backend, result, err)
	}
}

func networkApplyResult(ctx context.Context, id uint64, backend snapshotReader, result app.RuntimeSettingsResult, err error) networkMsg {
	// Changed survives a failure to publish the new endpoint after commit.
	return networkMsg{id: id, kind: "apply", result: result, err: err,
		saveOutcome: observeSave(ctx, backend, err == nil || result.Changed)}
}

func (m *Model) saveCoreEditor() tea.Cmd {
	p := &m.network
	c := p.Core
	if p.Step == "edit" {
		edit, changed := m.networkEditor().CoreProposal()
		if !changed {
			if p.Problem == "" {
				m.closeNetwork()
			}
			return nil
		}
		c.Edit, c.Confirmation = edit, nil
	} else if p.Step != "review" || c.Confirmation == nil {
		return nil
	}
	backend, edit, confirmation := m.backend, c.Edit, c.Confirmation
	ctx := m.newJob("ports-apply", notificationOperation{Key: p.Kind, Context: m.tr(p.Kind)})
	id := m.id
	p.BeginApply()
	m.message = m.tr("settings.coreSaving", m.tr(p.Kind))
	return tea.Batch(func() tea.Msg {
		review, err := backend.SaveCoreSettings(ctx, edit, confirmation)
		if review != nil && err == nil {
			return networkMsg{id: id, kind: "core-review", coreReview: review}
		}
		return networkMsg{id: id, kind: "apply", err: err, saveOutcome: observeSave(ctx, backend, err == nil)}
	}, m.spinner.Tick)
}
