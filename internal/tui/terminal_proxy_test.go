package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
)

type terminalBackend struct {
	*fakeBackend
	calls      int
	starts     int
	startError error
	fail       bool
}

func (b *terminalBackend) SetTerminalProxy(_ context.Context, enabled bool) error {
	b.calls++
	if b.fail {
		return errors.New("installation failed")
	}
	b.snapshot.TerminalProxy.Desired = enabled
	if !enabled && b.snapshot.TerminalProxy.State == "pending" {
		b.snapshot.TerminalProxy.State = "off"
		b.snapshot.TerminalProxy.ActivationCommand = ""
	}
	if enabled && !b.snapshot.TerminalProxy.Loaded {
		b.snapshot.TerminalProxy.Installed = true
		b.snapshot.TerminalProxy.State = "pending"
	}
	return nil
}

func TestOutdatedTerminalIntegrationCanUpdateWithStoppedCore(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.Active = false
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "bash", State: "outdated", Integration: "outdated"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	card := overviewFrame(m.navigationOptions()).Card("overview.card.dashboard.overview.network", 80)
	if hasAction(card.Targets, "terminal.updateIntegration") || hasAction(card.Targets, "terminal.toggle") || !hasAction(card.Targets, "network.configure") {
		t.Fatal("outdated integration should only offer configuration")
	}
	m = openTerminalSettingsForTest(t, m)
	if m.network.Focus != "terminal.updateIntegration" || !hasAction(m.targets, "terminal.updateIntegration") {
		t.Fatal("settings did not offer the integration update")
	}
	m.activateNetwork("terminal.default")
	if m.activateNetwork("terminal.updateIntegration") != nil || !m.network.Open || m.busy {
		t.Fatal("an update could discard unsaved settings")
	}
	m.activateNetwork("terminal.default")
	cmd := m.activateNetwork("terminal.updateIntegration")
	if cmd == nil || !m.busy {
		t.Fatal("missing update operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 0 || !m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Desired {
		t.Fatal("update changed session proxy intent or failed to refresh the snapshot")
	}
}

func TestFirstTerminalProxyEnableInstallsWithoutConfirmationAndAwaitsActivation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "bash", State: "uninstalled"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	cmd := m.activate("terminal.toggle")
	if m.form != "" || b.calls != 0 || !m.busy || cmd == nil {
		t.Fatal("first enable must directly start the asynchronous operation")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || !m.snapshot.TerminalProxy.Installed || m.snapshot.TerminalProxy.Applied || m.snapshot.TerminalProxy.State != "pending" {
		t.Fatal("saved request was confused with applied environment")
	}
	cmd = m.activate("terminal.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 2 || m.snapshot.TerminalProxy.Desired {
		t.Fatal("disable reinstalled or lost request")
	}
}

func TestTerminalProxyInstallationFailureDoesNotSaveSuccess(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend(), fail: true}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "zsh", State: "uninstalled"}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	cmd := m.activate("terminal.toggle")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || m.snapshot.TerminalProxy.Desired || m.snapshot.TerminalProxy.Installed || m.failure == "" {
		t.Fatal("failed install claimed success")
	}
}

func TestOverviewTerminalProxyShowsDesiredAndAppliedSeparately(t *testing.T) {
	for state, want := range map[string]string{
		"uninstalled": "dashboard.network.notSetUp",
		"incomplete":  "dashboard.network.incomplete",
		"conflict":    "dashboard.network.error",
		"error":       "dashboard.status.unknown", // No acknowledgment was read.
		"off":         "dashboard.network.off",
		"on":          "dashboard.network.on",
		"customized":  "dashboard.network.customized",
		"pending":     "dashboard.network.pending",
		"enabling":    "dashboard.network.enabling",
		"disabling":   "dashboard.network.disabling",
		"unsupported": "dashboard.network.manual",
	} {
		o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
		o.Snapshot.Service.Active, o.Snapshot.Service.State, o.Snapshot.TerminalPort = true, "active", 7897
		o.Snapshot.TerminalProxy = shellproxy.Status{State: state, Desired: state == "pending" || state == "customized", Pending: state == "pending", ActivationCommand: "source '/private/example/bash.sh'"}
		for _, width := range []int{16, 40, 100} {
			card := overviewFrame(o).Card("overview.card.dashboard.overview.network", width)
			assertCanvas(t, strings.Join(card.Lines, "\n"), width, len(card.Lines))
			assertRegions(t, card.Targets, width, len(card.Lines))
			if state == "unsupported" {
				if hasAction(card.Targets, "terminal.toggle") || width >= 40 && !strings.Contains(ansi.Strip(strings.Join(card.Lines, "\n")), o.Locale.T("terminal.title")) {
					t.Fatal("unsupported shell exposed a terminal proxy control")
				}
			}
			if width >= 100 {
				row := ansi.Strip(card.Lines[3])
				if !strings.Contains(row, o.Locale.T("terminal.title")) || !strings.Contains(row, o.Locale.T(want)) {
					t.Fatalf("missing terminal status %s in %q", state, row)
				}
			}
			if state == "customized" {
				if enabled, ok := o.networkView().TerminalStatus().Toggle.Intent(); enabled || !ok || !hasAction(card.Targets, "terminal.toggle") {
					t.Fatal("customized environment must still allow turning the terminal proxy off")
				}
			}
			if state == "pending" && (hasAction(card.Targets, "terminal.activation") || !hasAction(card.Targets, "network.configure")) {
				t.Fatal("pending activation should be accessed through configuration")
			}
		}
	}
}

func TestLoadedTerminalCanToggleAfterAnotherTerminalUninstallsFiles(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Service.State, b.snapshot.Service.Active = "active", true
	b.snapshot.TerminalProxy = shellproxy.Status{Shell: "bash", State: "off", Loaded: true}
	m := ready(b.fakeBackend)
	m.backend = b
	defer m.stopRuntime()
	cmd := m.activate("terminal.toggle")
	if m.form != "" || !m.busy || cmd == nil {
		t.Fatal("loaded terminal requested another install")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || m.snapshot.TerminalProxy.Installed {
		t.Fatal("loaded hook was not reused")
	}
}

func TestTerminalSwitchNeedsAnObservedRequestToRecoverFromShellErrors(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.State, o.Snapshot.Service.Active = "active", true
	for _, state := range []string{"", "conflict", "error"} {
		o.Snapshot.TerminalProxy = shellproxy.Status{State: state}
		if _, actionable := o.networkView().TerminalStatus().Toggle.Intent(); actionable {
			t.Fatalf("offered to invert an unread request in state %q", state)
		}
	}
	o.Snapshot.TerminalProxy = shellproxy.Status{State: "error", Loaded: true, Revision: 7, Desired: true}
	if target, ok := o.networkView().TerminalStatus().Toggle.Intent(); !ok || target {
		t.Fatal("a failed shell acknowledgment should still allow cancelling a known request")
	}
	// A failed off has a saved off intent, but the shell still owns the
	// variables. Retrying must not enable the proxy or start a stopped core.
	o.Snapshot.TerminalProxy = shellproxy.Status{State: "error", Loaded: true, Revision: 8, Managed: true, HookConfirmed: true}
	for _, active := range []bool{true, false} {
		o.Snapshot.Service.Active = active
		if !active {
			o.Snapshot.Service.State = "inactive"
		}
		if target, ok := o.networkView().TerminalStatus().Toggle.Intent(); !ok || target {
			t.Fatalf("failed off must offer another off, active=%t", active)
		}
	}
}

func TestTerminalAuthAllowsSavedAccountsAndKeepsWaitingCancellable(t *testing.T) {
	o := dashboardOptions{Snapshot: hostTUNBackend().snapshot}
	o.Snapshot.Service.Active = true
	o.Snapshot.TerminalAuthRequired = true
	for _, state := range []string{"off", "waiting"} {
		o.Snapshot.TerminalProxy = shellproxy.Status{State: state, Desired: state == "waiting"}
		sw := o.networkView().TerminalStatus()
		want, canToggle := sw.Toggle.Intent()
		if sw.Message != o.Locale.T("settings.network.authMismatch") || canToggle != (state == "waiting") || want {
			t.Fatalf("incorrect authentication action for %s", state)
		}
	}
	o.Snapshot.RuntimeSettings.ProxyUserCount = 2
	o.Snapshot.TerminalProxy = shellproxy.Status{State: "off", Loaded: true}
	sw := o.networkView().TerminalStatus()
	if want, ok := sw.Toggle.Intent(); !ok || !want || sw.Message != "" {
		t.Fatal("saved proxy accounts should allow enabling an authenticated listener")
	}
}

func (b *terminalBackend) EnsureTerminalProxy(ctx context.Context) (shellproxy.Status, error) {
	b.starts++
	if b.startError != nil {
		return shellproxy.Status{}, b.startError
	}
	b.snapshot.Service.State, b.snapshot.Service.Active, b.snapshot.TerminalPort = "active", true, 7897
	err := b.SetTerminalProxy(ctx, true)
	return b.snapshot.TerminalProxy, err
}

func TestTerminalStartsAfterConfirmationAndOffersActivation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash"}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend = b
	m.focus, m.width, m.height = "terminal.toggle", 120, 32
	m.layout()
	enter := special(tea.KeyEnter)
	m, _ = update(m, enter)
	if m.form != terminalForm || m.terminalPrompt.focus != "terminalPrompt.cancel" || b.starts != 0 {
		t.Fatal("must require explicit confirmation")
	}
	m, _ = update(m, enter)
	if m.form != "" || m.busy {
		t.Fatal("default action must cancel")
	}
	m, _ = update(m, enter)
	m, _ = update(m, special(tea.KeyTab))
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if m.busy || m.form != terminalForm {
		t.Fatal("repeat started core")
	}
	m, cmd := update(m, enter)
	b.snapshot.TerminalProxy.Pending = true
	b.snapshot.TerminalProxy.Revision = 1
	b.snapshot.TerminalProxy.ActivationCommand = "source '/home/a b/bash.sh'"
	m, _ = update(m, actionCmd(t, cmd)())
	if b.starts != 1 || b.calls != 1 || m.form != terminalForm || !strings.Contains(ansi.Strip(m.screen), m.tr("wizard.cancel")) || !strings.Contains(ansi.Strip(m.screen), m.tr("terminal.useNow")) {
		t.Fatal(m.form, ansi.Strip(m.screen))
	}
	m, cmd = update(m, special(tea.KeyEsc))
	m, _ = update(m, actionCmd(t, cmd)())
	if m.form != "" || m.quitting || m.snapshot.TerminalProxy.Desired || m.snapshot.TerminalProxy.State != "off" || b.calls != 2 {
		t.Fatal("escape should cancel activation")
	}
	cmd = m.terminalProxyAction(true)
	b.snapshot.TerminalProxy.ActivationCommand = "source '/home/a b/bash.sh'"
	m, _ = update(m, actionCmd(t, cmd)())
	if m.form != terminalForm {
		t.Fatal("retry should offer activation")
	}
	m.snapshot.TerminalProxy.State = "off"
	m, _ = update(m, enter)
	if m.quitting || m.form != "" || m.exitResult != (ExitResult{}) {
		t.Fatal("stale command was offered")
	}
}

func TestTerminalActivationExitResult(t *testing.T) {
	const command = "source '/home/a b/bash.sh'"
	for _, tc := range []struct {
		action string
		want   ExitResult
	}{
		{"enter", ExitResult{SubshellRevision: 7}},
		{"click", ExitResult{SubshellRevision: 7}},
		{"cancel", ExitResult{}},
		{"click-cancel", ExitResult{}},
		{"quit", ExitResult{}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			b := hostTUNBackend()
			b.snapshot.TerminalProxy = shellproxy.Status{State: "pending", Pending: true, Desired: true, Revision: 7, ActivationCommand: command}
			m := ready(b)
			defer m.stopRuntime()
			m.notification.operation.Page = m.page
			m.offerTerminalActivation()
			m.layout()
			backend := &terminalBackend{fakeBackend: b}
			m.backend = backend
			var cmd tea.Cmd
			m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			if m.quitting || m.terminalPrompt.focus != "terminalPrompt.confirm" {
				t.Fatal("repeat activated or moved the default choice")
			}
			switch tc.action {
			case "enter":
				m, _ = update(m, special(tea.KeyEnter))
			case "click":
				m, _ = clickTarget(t, m, "terminalPrompt.confirm")
			case "cancel":
				m, cmd = update(m, special(tea.KeyTab), special(tea.KeyEnter))
			case "click-cancel":
				m, cmd = clickTarget(t, m, "terminalPrompt.cancel")
			case "quit":
				m, _ = update(m, key("q"))
			}
			if strings.Contains(tc.action, "cancel") {
				m, _ = update(m, actionCmd(t, cmd)())
				if backend.calls != 1 || m.snapshot.TerminalProxy.Desired || m.snapshot.TerminalProxy.State != "off" {
					t.Fatal("cancel should turn the proxy off")
				}
			}
			if m.quitting == strings.Contains(tc.action, "cancel") || m.exitResult != tc.want {
				t.Fatalf("quitting=%t, exit result=%+v, want %+v", m.quitting, m.exitResult, tc.want)
			}
		})
	}
}

func TestTerminalActivationCopyRetainsRequestAndChecksRevision(t *testing.T) {
	for _, mode := range []string{"enter", "click", "stale"} {
		t.Run(mode, func(t *testing.T) {
			b := hostTUNBackend()
			const command = "source '/home/a b/bash.sh'"
			b.snapshot.TerminalProxy = shellproxy.Status{State: "pending", Pending: true, Desired: true, Revision: 7, ActivationCommand: command}
			m := ready(b)
			defer m.stopRuntime()
			m.notification.operation.Page = m.page
			m.offerTerminalActivation()
			m.layout()
			var cmd tea.Cmd
			switch mode {
			case "enter":
				m, _ = update(m, shiftTab())
				if m.terminalPrompt.focus != "terminalPrompt.copy" {
					t.Fatal("reverse traversal missed copy")
				}
				m, cmd = update(m, special(tea.KeyEnter))
			case "click":
				m, cmd = clickTarget(t, m, "terminalPrompt.copy")
			case "stale":
				m.snapshot.TerminalProxy.Revision++
				cmd = m.terminalPromptAction("terminalPrompt.copy")
				if cmd != nil {
					t.Fatal("copied an obsolete activation")
				}
				return
			}
			if cmd == nil || actionCmd(t, cmd)() != tea.SetClipboard(command)() || m.quitting || m.form != "" || !m.snapshot.TerminalProxy.Pending || m.busy {
				t.Fatal("copy changed or cancelled the pending activation")
			}
		})
	}
}

func TestTerminalTemporaryBashChoices(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, choice := range []string{"enter", "click", "cancel", "escape", "stale", "stopped", "unavailable"} {
			t.Run(language+"/"+choice, func(t *testing.T) {
				b := &terminalBackend{fakeBackend: hostTUNBackend()}
				b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: "dash", CanStartBash: true}
				b.snapshot.Service.Active, b.snapshot.Service.State, b.snapshot.TerminalPort = true, "active", 17891
				m := ready(b.fakeBackend)
				defer m.stopRuntime()
				m.backend, m.locale, m.focus = b, i18n.New(language), "terminal.toggle"
				m.width, m.height = 40, 16
				m.layout()
				enter := special(tea.KeyEnter)
				m, _ = update(m, enter)
				plain := ansi.Strip(m.screen)
				if !m.terminalPrompt.temporary || m.terminalPrompt.focus != "terminalPrompt.confirm" ||
					!strings.Contains(plain, "exit") || !strings.Contains(plain, m.tr("terminal.useNow")) ||
					!strings.Contains(plain, m.tr("wizard.cancel")) {
					t.Fatalf("missing temporary shell choice:\n%s", plain)
				}
				m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
				if m.form != terminalForm || m.quitting {
					t.Fatal("repeated key launched a shell")
				}
				switch choice {
				case "click":
					m, _ = clickTarget(t, m, "terminalPrompt.confirm")
				case "cancel":
					m, _ = update(m, special(tea.KeyTab), enter)
					if m.network.Open {
						t.Fatal("cancel opened settings")
					}
				case "escape":
					m, _ = update(m, special(tea.KeyEscape))
					if m.network.Open {
						t.Fatal("Escape opened settings")
					}
				default:
					switch choice {
					case "stale":
						m.snapshotStale = true
					case "stopped":
						m.snapshot.Service.Active, m.snapshot.Service.State = false, "inactive"
					case "unavailable":
						m.snapshot.TerminalProxy.CanStartBash = false
					}
					m, _ = update(m, enter)
				}
				start := choice == "enter" || choice == "click"
				if m.form != "" || m.quitting != start || m.exitResult != (ExitResult{TemporaryBash: start}) || b.calls != 0 || b.starts != 0 {
					t.Fatalf("unexpected shell handoff: %+v, quitting=%t, requests=%d", m.exitResult, m.quitting, b.calls)
				}
			})
		}
	}
}

func TestTerminalTemporaryBashStartsCoreOnlyAfterConfirmation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported", CanStartBash: true}
	b.control = func(_ context.Context, action string) error {
		if action != "start" {
			return errors.New("unexpected core action")
		}
		b.starts++
		b.snapshot.Service.Active, b.snapshot.Service.State, b.snapshot.TerminalPort = true, "active", 17891
		return nil
	}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend, m.focus = b, "terminal.toggle"
	m.layout()
	enter := special(tea.KeyEnter)
	m, _ = update(m, enter)
	if m.form != terminalForm || m.terminalPrompt.focus != "terminalPrompt.cancel" || b.starts != 0 {
		t.Fatal("starting the core must default to cancel")
	}
	m, cmd := update(m, special(tea.KeyTab), enter)
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.terminalPrompt.temporary || m.quitting || b.starts != 1 || b.calls != 0 {
		t.Fatalf("core start skipped the temporary shell choice: %s", ansi.Strip(m.screen))
	}
}

func TestTerminalTemporaryBashRetryAfterUnconfirmedStart(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported", Shell: "dash", CanStartBash: true}
	b.control = func(context.Context, string) error {
		b.starts++
		b.snapshot.Service.Active, b.snapshot.Service.State = true, "active"
		b.snapshot.TerminalPortIssue = app.TerminalProbeFailed
		return errors.New("could not confirm startup")
	}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend, m.focus = b, "terminal.toggle"
	m.layout()
	enter := special(tea.KeyEnter)
	m, cmd := update(m, enter, special(tea.KeyTab), enter)
	m, _ = update(m, actionCmd(t, cmd)())
	if m.form != "" || m.quitting || m.exitResult.TemporaryBash || hasAction(m.targets, "terminal.toggle") {
		t.Fatal("unverified startup offered a shell")
	}
	// Only a new, verified observation and another user action can proceed.
	b.snapshot.TerminalPortIssue, b.snapshot.TerminalPort = 0, 17891
	m.adoptSnapshot(b.snapshot)
	m.focus = "terminal.toggle"
	m.layout()
	m, _ = update(m, enter)
	if !m.terminalPrompt.temporary || m.quitting || b.starts != 1 || b.calls != 0 {
		t.Fatalf("retry did not reuse the running core: %s", ansi.Strip(m.screen))
	}
}

func TestTerminalStartPortRetryKeepsProxyRequest(t *testing.T) {
	conflict := testStartConflict(7897, 7898)
	b := &terminalBackend{fakeBackend: hostTUNBackend(), startError: conflict}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash", Loaded: true}
	b.startWithPort = func(_ context.Context, c *app.StartPortConflict, port int) error {
		if c != conflict || port != 7898 {
			t.Fatal("unexpected retry")
		}
		b.snapshot.Service.State, b.snapshot.Service.Active, b.snapshot.TerminalPort = "active", true, port
		return nil
	}
	m := ready(b.fakeBackend)
	defer m.stopRuntime()
	m.backend = b
	m.width, m.height = 120, 32
	cmd := m.startTerminalProxy(nil, 0)
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.network.Open || !m.network.StartTerminal || b.calls != 0 {
		t.Fatal("missing port review")
	}
	cmd = m.startPortAction("ports.start")
	m, _ = update(m, actionCmd(t, cmd)())
	if b.starts != 1 || b.calls != 1 || !m.snapshot.TerminalProxy.Desired || m.network.Open {
		t.Fatal("retry lost proxy request or tried to restart")
	}
}
