package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func integrationModel(t *testing.T, status shellproxy.Status) Model {
	t.Helper()
	b := hostTUNBackend()
	b.snapshot.TerminalProxy = status
	b.snapshot.Service.Active = false
	m := ready(b)
	m.width, m.height = 120, 32
	return openTerminalSettingsForTest(t, m)
}

func TestTerminalIntegrationActionsFollowStartupState(t *testing.T) {
	const install, repair, change, remove = "terminal.installIntegration", "terminal.repairIntegration", "terminal.updateIntegration", "terminal.removeIntegration"
	for _, test := range []struct {
		state, integration string
		actions            []string
	}{
		{"uninstalled", "uninstalled", []string{install}},
		{"off", "installed", []string{remove}},
		{"pending", "installed", []string{remove}},
		{"outdated", "outdated", []string{change, remove}},
		{"incomplete", "incomplete", []string{repair, remove}},
		{"on", "incomplete", []string{repair, remove}},
		{"off", "removing", []string{remove}},
		{"conflict", "conflict", nil},
		{"unsupported", "", nil},
		{"on", "", nil}, // temporary Bash
	} {
		t.Run(test.state+"-"+test.integration, func(t *testing.T) {
			m := integrationModel(t, shellproxy.Status{Shell: "bash", State: test.state, Integration: test.integration})
			defer m.stopRuntime()
			for _, lang := range []string{i18n.Chinese, i18n.English} {
				m.locale = i18n.New(lang)
				for _, size := range [][2]int{{120, 32}, {80, 24}, {40, 16}, {26, 13}} {
					m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					assertScreen(t, m, size[0], size[1])
					var actions []string
					for _, id := range m.network.Controls {
						if network.IntegrationAction(id) != "" {
							actions = append(actions, id)
						}
					}
					if !slices.Equal(actions, test.actions) || m.network.Focus == remove {
						t.Fatalf("%s %v: controls %v, focus %q", lang, size, actions, m.network.Focus)
					}
				}
			}
			for _, id := range test.actions {
				m.snapshotStale = true
				if m.activateNetwork(id) != nil || m.busy || m.network.Step != "edit" {
					t.Fatalf("dispatched %s on a stale observation", id)
				}
				m.snapshotStale = false
				m.network.Terminal.DefaultEnabled = !m.network.Terminal.OriginalDefault
				if m.activateNetwork(id) != nil || m.busy || m.network.Step != "edit" {
					t.Fatalf("%s could discard an unsaved preference", id)
				}
				m.network.Terminal.DefaultEnabled = m.network.Terminal.OriginalDefault
			}
		})
	}
}

func TestTerminalIntegrationManualInstallAndRemoveUseDetectedShell(t *testing.T) {
	m := integrationModel(t, shellproxy.Status{Shell: "zsh", State: "uninstalled", Integration: "uninstalled"})
	defer m.stopRuntime()
	m.network.Terminal.CopyFormat = "fish"
	m, cmd := clickTarget(t, m, "terminal.installIntegration")
	if !m.busy || m.activateNetwork("terminal.installIntegration") != nil {
		t.Fatal("manual install did not guard repeat submissions")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || m.network.Focus != "terminal.copyActivation" || m.snapshot.TerminalProxy.Shell != "zsh" ||
		!m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Desired || m.snapshot.TerminalDefault || m.snapshot.Service.Active {
		t.Fatalf("manual install changed the session or failed to expose loading: %+v", m.snapshot.TerminalProxy)
	}
	if got := m.activateNetwork("terminal.copyActivation")(); got != tea.SetClipboard("source '/test/zsh.sh'")() {
		t.Fatalf("activation used the selected clipboard format: %v", got)
	}
	m, _ = clickTarget(t, m, "terminal.removeIntegration")
	if m.network.Focus != "terminalRemoval.cancel" || !strings.Contains(ansi.Strip(m.screen), "Remove Zsh integration?") {
		t.Fatal("confirmation did not name the detected shell or default to cancel")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || !m.network.Open || m.network.Step != "edit" || m.network.Terminal.CopyFormat != "fish" || m.network.Focus != "terminal.removeIntegration" {
		t.Fatal("safe default should return to the same editor and clipboard format")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab))
	if m.network.Focus != "terminalRemoval.confirm" {
		t.Fatal("tab should select removal")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}, tea.WindowSizeMsg{Width: 24, Height: 8})
	if m.network.Focus != "terminalRemoval.cancel" || m.busy || m.activateNetwork("terminalRemoval.confirm") != nil {
		t.Fatal("repeat or undersized confirmation submitted removal")
	}
	m, _ = update(m, special(tea.KeyEscape), tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.network.Step != "edit" {
		t.Fatal("escape did not restore the editor")
	}
	m, _ = clickTarget(t, m, "terminal.removeIntegration")
	m, cmd = clickTarget(t, m, "terminalRemoval.confirm")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.snapshot.TerminalProxy.Installed || m.exitResult.RemovalSession != "" || !hasAction(m.targets, "terminal.installIntegration") {
		t.Fatal("removing an unloaded integration must finish immediately")
	}
}

func TestTerminalIntegrationLoadedRemovalDefersCleanupToExit(t *testing.T) {
	m := integrationModel(t, shellproxy.Status{Shell: "fish", State: "on", Loaded: true, SessionID: "fish-session", Installed: true, Integration: "installed"})
	defer m.stopRuntime()
	m, _ = clickTarget(t, m, "terminal.removeIntegration")
	m, cmd := update(m, special(tea.KeyTab), special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.exitResult.RemovalSession != "fish-session" || m.quitting || !m.network.Open || !m.snapshot.TerminalProxy.Installed {
		t.Fatal("lost the deferred cleanup or claimed removal before the shell acknowledged")
	}
	for _, action := range []string{"terminal.removeIntegration", "terminal.default", "terminal.copyActivation"} {
		if hasAction(m.targets, action) || m.activateNetwork(action) != nil {
			t.Fatalf("offered %s during detach", action)
		}
	}
	if m.navigationOptions().networkView().TerminalStatus().Toggle.Enabled() {
		t.Fatal("toggle can race a pending detach")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.exitResult.RemovalSession != "fish-session" {
		t.Fatal("closing settings discarded the scheduled cleanup")
	}
}

func TestTerminalIntegrationPendingRepairKeepsAutomaticEnable(t *testing.T) {
	m := integrationModel(t, shellproxy.Status{
		Shell: "bash", State: "incomplete", Integration: "incomplete", Pending: true, Desired: true,
	})
	defer m.stopRuntime()
	m.snapshot.Service.Active = true
	if on, ok := m.navigationOptions().networkView().TerminalStatus().Toggle.Intent(); !ok || !on {
		t.Fatal("manual repair displaced the automatic enable path")
	}
	m, _ = clickTarget(t, m, "terminal.removeIntegration")
	if !strings.Contains(ansi.Strip(m.screen), "pending activation") {
		t.Fatal("confirmation did not explain that removal cancels pending activation")
	}
}

func TestTerminalIntegrationRemovalRejectsStaleTarget(t *testing.T) {
	for _, change := range []func(*shellproxy.Status){
		func(s *shellproxy.Status) { s.Shell = "fish" },
		func(s *shellproxy.Status) { s.SessionID, s.Loaded = "new", true },
		func(s *shellproxy.Status) { s.Revision++ },
		func(s *shellproxy.Status) { s.Integration = "outdated" },
	} {
		m := integrationModel(t, shellproxy.Status{Shell: "bash", State: "off", Installed: true, Integration: "installed"})
		defer m.stopRuntime()
		m, _ = clickTarget(t, m, "terminal.removeIntegration")
		change(&m.snapshot.TerminalProxy)
		m, _ = update(m, special(tea.KeyTab), special(tea.KeyEnter))
		if m.busy || m.network.Step != "edit" || m.network.Problem == "" || !m.snapshot.TerminalProxy.Installed {
			t.Fatalf("confirmed a different target than displayed: %+v", m.snapshot.TerminalProxy)
		}
	}
}

type failedIntegrationBackend struct{ *fakeBackend }

func (b *failedIntegrationBackend) ManageTerminalIntegration(context.Context, string, shellproxy.IntegrationAction) (app.TerminalIntegrationResult, error) {
	return app.TerminalIntegrationResult{Status: shellproxy.Status{Shell: "bash", State: "conflict", Integration: "conflict"}}, errors.New("startup file changed")
}

func TestTerminalIntegrationFailureKeepsEditorAndRefreshesFiles(t *testing.T) {
	m := integrationModel(t, shellproxy.Status{Shell: "bash", State: "incomplete", Integration: "incomplete"})
	defer m.stopRuntime()
	m.backend = &failedIntegrationBackend{m.backend.(*fakeBackend)}
	m, cmd := update(m, special(tea.KeyEnter))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.network.Problem == "" || !m.network.Open || m.busy || m.network.Step != "edit" || hasAction(m.targets, "terminal.repairIntegration") ||
		m.snapshot.TerminalProxy.Integration != "conflict" || m.network.Terminal.IntegrationNotice != "" {
		t.Fatal("failed action disappeared, claimed success, or retained stale repair")
	}
}
