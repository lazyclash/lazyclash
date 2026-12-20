package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func terminalConfigModel(t *testing.T, backend *fakeBackend) Model {
	t.Helper()
	backend.snapshot.TerminalProxy = shellintegration.Status{State: "off", Shell: "bash"}
	m := ready(backend)
	m.page, m.focus = "settings", "network.terminalDetails"
	cmd := m.activate(m.focus)
	m, _ = update(m, actionCmd(t, cmd)())
	if !m.ports.open || m.ports.step != "edit" || m.ports.focus != "terminal.ports" {
		t.Fatalf("terminal settings did not open for editing: %s, %s", m.ports.step, m.ports.focus)
	}
	return m
}

func TestTerminalProxyReadoutSpacingTracksHeight(t *testing.T) {
	m := terminalConfigModel(t, hostTUNBackend())
	defer m.stopRuntime()
	for _, tc := range []struct{ width, height, stride int }{
		{230, 50, 2}, {120, 32, 2}, {80, 16, 1}, {120, 32, 2},
	} {
		m, _ = update(m, tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
		lines := strings.Split(ansi.Strip(m.screen), "\n")
		shell, state := -1, -1
		for y, line := range lines {
			if strings.Contains(line, m.tr("network.terminalConfig.shell")) {
				shell = y
			}
			if strings.Contains(line, m.tr("network.terminalConfig.state")) {
				state = y
			}
		}
		if shell < 0 || state-shell != tc.stride {
			t.Fatalf("%dx%d: shell at %d, state at %d, want stride %d", tc.width, tc.height, shell, state, tc.stride)
		}
		hit := findTarget(t, m, "terminal.ports")
		row := ansi.Cut(lines[hit.Y], hit.X, hit.X+hit.W)
		if !strings.Contains(row, m.tr("settings.proxyPorts")) || !strings.HasSuffix(row, "❯") || hit.W < 60 {
			t.Fatalf("%dx%d: misaligned port shortcut %q", tc.width, tc.height, row)
		}
	}
}

func TestTerminalProxyPortsShortcutPreservesDraftAndReturnFocus(t *testing.T) {
	for _, method := range []string{"keyboard", "mouse"} {
		t.Run(method, func(t *testing.T) {
			b := hostTUNBackend()
			b.snapshot.TerminalBypass.Custom = "old.test"
			m := terminalConfigModel(t, b)
			defer m.stopRuntime()
			if m.ctrlCHasDraft() || m.ports.field("ports.mixed") != nil || hasAction(m.targets, "ports.mixed") || hasAction(m.targets, "ports.save") {
				t.Fatal("terminal settings exposed a writable port or started dirty")
			}
			m.portsActivate("terminal.default")
			m.ports.focus, m.ports.reveal = "terminal.ports", true
			m, _ = update(m, tea.WindowSizeMsg{Width: 40, Height: 16})
			if method == "keyboard" {
				m, _ = update(m, special(tea.KeyEnter))
			} else {
				m, _ = click(m, findTarget(t, m, "terminal.ports"))
			}
			if m.ports.kind != "proxy" || m.ports.focus != "ports.mixed" || !hasAction(m.targets, "ports.mixed") || !m.ctrlCHasDraft() {
				t.Fatal("jump missed the existing port editor or lost the suspended terminal draft")
			}
			m.ports.mixed.SetValue("18080")
			if method == "keyboard" {
				m, _ = update(m, special(tea.KeyEscape))
			} else {
				m, _ = click(m, findTarget(t, m, "ports.cancel"))
			}
			if m.ports.kind != "terminal" || m.ports.focus != "terminal.ports" ||
				!m.ports.terminal.defaultEnabled ||
				m.ports.current.MixedPort != 7897 || m.ports.terminal.mixedPort != 7897 || !m.ctrlCHasDraft() || !hasAction(m.targets, "terminal.ports") {
				t.Fatal("return lost focus, changed listeners or discarded typed terminal settings")
			}
			hit := findTarget(t, m, "terminal.ports")
			row := ansi.Strip(ansi.Cut(strings.Split(m.screen, "\n")[hit.Y], hit.X, hit.X+hit.W))
			if strings.Contains(row, "›") != (method == "keyboard") {
				t.Fatalf("nested editor changed the opener's focus appearance: %q", row)
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.ports.open || m.focus != "network.terminalDetails" || b.snapshot.TerminalDefault || b.snapshot.TerminalBypass.Custom != "old.test" || m.ctrlCHasDraft() {
				t.Fatal("terminal cancel lost the origin or committed a draft")
			}
		})
	}
}

func TestTerminalProxyPortStagesAndSavesWithPreferencesOnce(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.TerminalDefault = true
	b.snapshot.TerminalBypass.Custom = "old.test"
	writes := 0
	b.applySettings = func(_ context.Context, plan app.RuntimeSettingsPlan) (app.RuntimeSettingsResult, error) {
		writes++
		if plan.Proposed.MixedPort != 18080 || plan.Proposed.ControllerPort != 9097 ||
			plan.Current.MixedPort != 7897 {
			t.Fatal("wrong listener baseline or hidden controller change")
		}
		return app.RuntimeSettingsResult{Changed: plan.Changed, Settings: plan.Proposed}, nil
	}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate("terminal.default")
	m, _ = update(m, special(tea.KeyEnter))
	if hasAction(m.targets, "ports.http") || !strings.Contains(ansi.Strip(m.screen), m.tr("network.terminalConfig.confirm")) {
		t.Fatal("nested editor offered unrelated ports or omitted the stage action")
	}
	m.ports.mixed.SetValue("9097")
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.ports.focus != "ports.mixed" || m.ports.mixed.Err == nil {
		t.Fatal("port conflict did not focus the mixed-port input")
	}
	m.ports.mixed.SetValue("18080")
	m.layout()
	m, _ = click(m, findTarget(t, m, "ports.save"))
	if writes != 0 || m.busy || m.ports.terminal.mixedPort != 18080 || !b.snapshot.TerminalDefault || b.snapshot.TerminalBypass.Custom != "old.test" ||
		m.ports.kind != "terminal" || m.ports.current.MixedPort != 7897 || !m.ctrlCHasDraft() || !hasAction(m.targets, "ports.save") {
		t.Fatal("port save also applied preferences or failed to resume the editor")
	}
	m = finishDirectSave(t, m, m.preparePorts())
	if writes != 1 || b.snapshot.TerminalDefault || b.snapshot.TerminalBypass.Custom != "old.test" || m.focus != "network.terminalDetails" {
		t.Fatal("terminal save did not apply all changes in one transaction")
	}
}

func TestTerminalPortEditsRespectOtherListenersAndParentCancel(t *testing.T) {
	b := hostTUNBackend()
	saved := app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	saved.HTTPPort = 19080
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) { return saved, nil }
	b.prepareSettings = func(context.Context, app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		t.Fatal("cancelling a terminal draft reached preflight")
		return app.RuntimeSettingsPlan{}, nil
	}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m, _ = update(m, special(tea.KeyEnter))
	m.ports.mixed.SetValue("")
	m, _ = update(m, tea.PasteMsg{Content: "19080"})
	m, _ = update(m, special(tea.KeyEnter))
	if m.ports.kind != "proxy" || m.ports.mixed.Err == nil || hasAction(m.targets, "ports.save") {
		t.Fatal("hidden HTTP port was not checked for conflicts")
	}
	m.ports.mixed.SetValue("18080")
	m, _ = update(m, special(tea.KeyEnter))
	if m.ports.kind != "terminal" || m.ports.current != saved || !m.ctrlCHasDraft() {
		t.Fatal("staging changed saved settings or lost dirty state")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.open || m.ctrlCHasDraft() || m.portsActivate("ports.save") != nil || m.busy {
		t.Fatal("cancel retained or submitted the port draft")
	}
}

func TestTerminalAuthMismatchExplainsBothAccessMethods(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := terminalConfigModel(t, hostTUNBackend())
		defer m.stopRuntime()
		m.locale = i18n.New(lang)
		m.snapshot.Service.Active, m.snapshot.TerminalPort, m.snapshot.TerminalAuthRequired = true, 18080, true
		for _, shell := range []string{"bash", "dash", "other"} {
			state := "unsupported"
			if shell == "bash" {
				state = "waiting"
			}
			m.snapshot.TerminalProxy = shellintegration.Status{State: state, Shell: shell}
			d, _, _ := m.portsDocument(54)
			compact := func(text string) string { return strings.Join(strings.Fields(ansi.Strip(text)), "") }
			text := compact(strings.Join(d.lines, "\n"))
			if !strings.Contains(text, compact(m.tr("network.terminalConfig.authMismatch"))) ||
				!strings.Contains(text, compact(m.tr("network.terminalConfig.checkConfig"))) ||
				strings.Contains(text, compact(m.tr("network.terminalConfig.authHelp"))) ||
				strings.Contains(text, compact(m.tr("network.manualConfig.instructions", shell))) ||
				strings.Contains(text, compact(m.tr("terminal.state.waiting"))) {
				t.Fatalf("%s/%s: incorrect diagnosis %q", lang, shell, text)
			}
			for _, id := range []string{credentialHTTP, credentialSOCKS, "terminal.copyApply", "terminal.viewApply"} {
				if hasAction(d.targets, id) || m.portsActivate(id) != nil {
					t.Fatalf("%s: offered unusable action %s", shell, id)
				}
			}
			if shell == "dash" && (!hasAction(d.targets, "terminal.copyRestore") || m.manualClipboard("terminal.copyRestore") == "") {
				t.Fatal("restoring the caller's environment must remain possible")
			}
		}
		m.snapshot.RuntimeSettings.ProxyUserCount = 1
		d, _, _ := m.portsDocument(54)
		if !hasAction(d.targets, credentialHTTP) {
			t.Fatal("copy did not become available after a matching snapshot")
		}
	}
}

func TestTerminalReadOnlyEndpointUsesOnlyObservedAddress(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := terminalConfigModel(t, hostTUNBackend())
		defer m.stopRuntime()
		m.locale = i18n.New(lang)
		m.snapshot.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: "dash"}
		m.snapshot.Service.Active, m.snapshot.TerminalPort = true, 18080
		text := func() string {
			d, _, _ := m.portsDocument(76)
			return ansi.Strip(strings.Join(d.lines, "\n"))
		}
		if body := text(); !strings.Contains(body, "127.0.0.1:18080") || !strings.Contains(body, layout.Pair(m.tr("network.terminalConfig.savedPort"), "7897", 76)) || strings.Contains(body, "127.0.0.1:7897") {
			t.Fatalf("live and saved port confused: %s", body)
		}
		m.snapshot.Service.Active = false
		if body := text(); strings.Contains(body, "127.0.0.1:") || !strings.Contains(body, m.tr("network.manualConfig.stopped")) {
			t.Fatalf("stopped service exposed a stale address: %s", body)
		}
		m.snapshotStale = true
		m.layout()
		if hasAction(m.targets, "terminal.ports") || m.portsActivate("terminal.ports") != nil || m.busy {
			t.Fatal("stale snapshot still offered a port edit")
		}
	}
}

func TestTerminalPortRestartReviewDefaultsToBack(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Service: service.Status{Active: true}}}
	b.prepareSettings = func(_ context.Context, next app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		return app.RuntimeSettingsPlan{Current: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}, Proposed: next, Changed: true, Active: true, RestartRequired: true}, nil
	}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m, _ = update(m, special(tea.KeyEnter))
	m.ports.mixed.SetValue("18080")
	if !m.ctrlCHasDraft() {
		t.Fatal("port draft was hidden by the clean terminal parent")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || !m.ctrlCHasDraft() || m.ports.kind != "terminal" {
		t.Fatal("staging did not restore the dirty terminal draft")
	}
	m, _ = update(m, actionCmd(t, m.preparePorts())())
	if m.ports.step != "review" || !strings.Contains(ansi.Strip(m.screen), "7897 → 18080") || m.ports.focus != "ports.back" {
		t.Fatal("terminal port restart review did not focus Back")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if !m.ports.open || m.busy || m.ports.step != "edit" || m.ports.terminal.mixedPort != 18080 {
		t.Fatal("Enter did not return to the draft without a restart")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.ports.kind != "proxy" || m.ports.mixed.Value() != "18080" {
		t.Fatal("reopening the mixed port editor discarded the draft")
	}
}

func TestTerminalSettingsShowShellSyncDiagnostic(t *testing.T) {
	m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
	m.snapshot.TerminalProxy.State = "error"
	m.snapshot.TerminalProxy.HookConfirmed = true
	m.snapshot.TerminalProxy.Detail = "the shell hook could not apply or restore proxy variables"
	d := wizardDocument{locale: m.locale, width: 78}
	m.terminalConfigFields(&d)
	if !strings.Contains(ansi.Strip(strings.Join(d.lines, "\n")), m.locale.Detail(m.snapshot.TerminalProxy.Detail)) {
		t.Fatal("terminal settings omitted the shell synchronization diagnostic")
	}
}

func TestManualPortDiagnosticsKeepOnlyRestore(t *testing.T) {
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		m := terminalConfigModel(t, hostTUNBackend())
		defer m.stopRuntime()
		m.locale = i18n.New(lang)
		m.snapshot.Service.Active = true
		m.snapshot.TerminalProxy = shellintegration.Status{State: "unsupported", Shell: "dash"}
		for issue, key := range map[app.TerminalPortIssue]string{
			0: "portUnknown", app.TerminalPortDisabled: "portDisabled", app.TerminalBindExcluded: "bindExcluded",
			app.TerminalAccessDenied: "accessDenied", app.TerminalProbeFailed: "probeFailed",
		} {
			m.snapshot.TerminalPortIssue = issue
			d, _, _ := m.portsDocument(32)
			compact := func(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }
			text := compact(strings.Join(d.lines, "\n"))
			if !strings.Contains(text, compact(m.tr("network.manualConfig."+key))) ||
				strings.Contains(text, compact(m.tr("network.manualConfig.instructions", "dash"))) ||
				!hasAction(d.targets, "terminal.copyRestore") || hasAction(d.targets, "terminal.copyApply") || hasAction(d.targets, "terminal.copyHTTP") {
				t.Fatalf("%s/%s: missing diagnosis or invalid manual action: %s", lang, key, text)
			}
		}
	}
}

func TestTerminalConfigRejectsConcurrentControllerPortChange(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	b.prepareSettings = func(_ context.Context, proposed app.RuntimeSettings) (app.RuntimeSettingsPlan, error) {
		return app.RuntimeSettingsPlan{Current: app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9200}, Proposed: proposed}, nil
	}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate("terminal.default")
	m, _ = update(m, actionCmd(t, m.preparePorts())())
	if m.ports.step != "edit" || m.ports.err == "" || hasAction(m.targets, "ports.apply") {
		t.Fatal("a hidden controller-port change could be submitted")
	}
}

func TestTerminalActivationShowsAndCopiesThePendingShellCommand(t *testing.T) {
	const command = "source '/home/用户/My Network Tools/.config/custom dir/it'\\''s/bash.sh'"
	b := hostTUNBackend()
	b.snapshot.TerminalProxy = shellintegration.Status{State: "pending", Desired: true, Pending: true, ActivationCommand: command}
	for _, width := range []int{120, 40} {
		m := ready(b)
		defer m.stopRuntime()
		m.width, m.height = width, 16
		m = openTerminalSettingsForTest(t, m)
		if m.ports.focus != "terminal.copyActivation" || m.busy || !strings.Contains(ansi.Strip(m.screen), m.tr("network.terminalConfig.title")) {
			t.Fatalf("pending command did not receive focus in terminal settings at width %d", width)
		}
		if width == 120 && !strings.Contains(ansi.Strip(m.screen), command) {
			t.Fatal("a command that fits in a wide terminal was split across rows")
		}
		closeButton := findTarget(t, m, "ports.cancel")
		copyButton := findTarget(t, m, "terminal.copyActivation")
		rows := strings.Split(ansi.Strip(m.screen), "\n")
		if !strings.Contains(rows[copyButton.Y], "⧉") {
			t.Fatalf("%d columns: missing copy action: %q", width, rows[copyButton.Y])
		}
		var cmd tea.Cmd
		m, cmd = update(m, special(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("Enter on Copy command did not write to the terminal clipboard")
		}
		if actionCmd(t, cmd)() != tea.SetClipboard(command)() {
			t.Fatal("clipboard request lost shell quoting")
		}
		notice := requireCopyNotification(t, m, m.tr("notification.copyRequested"))
		if copyButton.W != 4 || copyButton.Tooltip.MessageKey != "tooltip.copy" ||
			findTarget(t, m, "ports.cancel") != closeButton || findTarget(t, m, "terminal.copyActivation") != copyButton {
			t.Fatal("Copy should keep its natural width and position while feedback is visible")
		}
		// The toast is drawn above the dialog and keeps counting down. It is
		// not part of the dialog's focus order, and closing it keeps Copy focused.
		if noticeByID(t, m, notice.ID).started.IsZero() || len(m.notification.overlays) != 1 {
			t.Fatal("copy feedback was hidden or paused above the dialog")
		}
		m, _ = click(m, noticeTarget(t, m, noticeCloseID(notice.ID)))
		if m.notification.copyNotificationIndex() >= 0 || m.ports.focus != copyButton.ID || !m.ports.open {
			t.Fatal("dismissing the toast should keep focus on Copy")
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.ports.open || m.focus != "network.terminalDetails" {
			t.Fatal("Escape did not return to the activation command")
		}
		m, cmd = update(m, special(tea.KeyEnter))
		m, _ = update(m, actionCmd(t, cmd)())
		if !m.ports.open || m.ports.focus != "terminal.copyActivation" {
			t.Fatal("keyboard could not reopen the activation command")
		}
		m, _ = click(m, findTarget(t, m, "ports.cancel"))
		if m.ports.open || m.focus != "network.terminalDetails" {
			t.Fatal("clicking Close did not return to the command")
		}
	}
}

func TestTerminalActivationDropsACommandThatIsNoLongerPending(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.TerminalProxy = shellintegration.Status{State: "pending", Pending: true, ActivationCommand: "source '/home/test/bash.sh'"}
	m := ready(b)
	defer m.stopRuntime()
	m.width, m.height = 120, 32
	m = openTerminalSettingsForTest(t, m)
	b.snapshot.TerminalProxy.State, b.snapshot.TerminalProxy.Pending = "off", false
	m.adoptSnapshot(b.snapshot)
	m.layout()
	if hasAction(m.targets, "terminal.copyActivation") || strings.Contains(ansi.Strip(m.screen), "bash.sh") {
		t.Fatal("a stale command was still available")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.open || m.focus != "network.terminalDetails" {
		t.Fatal("closing the dialog restored a missing action")
	}
}

func TestTerminalSettingsCopyPendingCommandBesideDraft(t *testing.T) {
	const command = "source '/home/用户/my  tools/it'\\''s/bash.sh'"
	const copyID = "terminal.copyActivation"
	for _, width := range []int{120, 40} {
		m := terminalConfigModel(t, &fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.snapshot.TerminalProxy = shellintegration.Status{State: "pending", Shell: "bash", Pending: true, ActivationCommand: command}
		m.portsActivate("terminal.default")
		m, _ = update(m, tea.WindowSizeMsg{Width: width, Height: 24})
		back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
		m, _ = update(m, back)
		if m.ports.focus != copyID {
			t.Fatalf("%d columns: Shift+Tab from the port focused %s", width, m.ports.focus)
		}
		hit := findTarget(t, m, copyID)
		row := strings.Split(ansi.Strip(m.screen), "\n")[hit.Y]
		if !strings.Contains(row, "bash.sh'") || width == 120 && !strings.Contains(row, command) {
			t.Fatalf("%d columns: Copy did not follow the last line of the command", width)
		}
		m, _ = update(m, special(tea.KeyTab))
		if m.ports.focus != "terminal.ports" {
			t.Fatalf("%d columns: Tab from Copy focused %s", width, m.ports.focus)
		}
		var cmd tea.Cmd
		if width == 120 {
			m, cmd = click(m, findTarget(t, m, copyID))
		} else {
			m, _ = update(m, back)
			m, cmd = update(m, special(tea.KeyEnter))
		}
		if actionCmd(t, cmd)() != tea.SetClipboard(command)() || !m.ports.open || !m.ports.terminal.defaultEnabled {
			t.Fatal("copy lost shell quoting or discarded the terminal draft")
		}
		requireCopyNotification(t, m, m.tr("notification.copyRequested"))

		m.snapshot.TerminalProxy.Pending = false
		m.layout()
		if hasAction(m.targets, copyID) || m.ports.focus == copyID || m.portsActivate(copyID) != nil {
			t.Fatal("copy remained available after activation")
		}
	}
}

func TestTerminalActivationCopyFitsAfterWrappedCommand(t *testing.T) {
	const firstLine = "source '/示例/abcde/"
	width := ansi.StringWidth(firstLine)
	m := Model{locale: i18n.New(i18n.Chinese)}
	for _, tc := range []struct {
		name, lastLine string
		inline         bool
	}{
		{"room to spare", "bash.sh'", true},
		{"exactly fits", "路径/xxxbash.sh'", true},
		{"one cell short", "路径/xxxxbash.sh'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := wizardDocument{width: width}
			m.activationCommand(&d, firstLine+tc.lastLine)
			want := []string{firstLine, tc.lastLine}
			x := ansi.StringWidth(tc.lastLine)
			if tc.inline {
				want[1] += "  ⧉"
			} else {
				want = append(want, "  ⧉")
				x = 0
			}
			if len(d.lines) != len(want) {
				t.Fatalf("rendered %d lines, want %d", len(d.lines), len(want))
			}
			for i, line := range d.lines {
				if got := strings.TrimRight(ansi.Strip(line), " "); got != want[i] || ansi.StringWidth(line) > width {
					t.Errorf("line %d = %q, want %q within %d cells", i, got, want[i], width)
				}
			}
			hit := findTarget(t, Model{targets: d.targets}, "terminal.copyActivation")
			if hit.X != x || hit.Y != len(want)-1 || hit.W != 4 || hit.X+hit.W > width {
				t.Fatalf("copy hit region does not cover the rendered action: %+v", hit)
			}
		})
	}
}

func TestNetworkConfigFloatsCenteredWithVisibleBackground(t *testing.T) {
	for _, kind := range []string{"terminal", "tun"} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		cmd := m.openNetworkConfig(kind)
		if cmd != nil {
			m, _ = update(m, actionCmd(t, cmd)())
		}
		for _, size := range [][2]int{{160, 45}, {120, 32}, {80, 24}, {40, 16}} {
			w, h := size[0], size[1]
			m.width, m.height = w, h
			backgroundRow := strings.Repeat(".", w)
			base := strings.TrimSuffix(strings.Repeat(backgroundRow+"\n", h), "\n")
			screen, targets := m.renderPorts(base)
			lines := strings.Split(ansi.Strip(screen), "\n")
			top, bottom, left, right := -1, -1, -1, -1
			for y, line := range lines {
				if line == backgroundRow {
					continue
				}
				if top == -1 {
					top = y
					left = len(line) - len(strings.TrimLeft(line, "."))
					right = len(line) - len(strings.TrimRight(line, "."))
				}
				bottom = h - y - 1
			}
			if left < 1 || top < 1 || right-left < 0 || right-left > 1 || bottom-top < 0 || bottom-top > 1 || lines[0] != strings.Repeat(".", w) {
				t.Fatalf("%s in %dx%d has incorrect margins L%d R%d T%d B%d\n%s", kind, w, h, left, right, top, bottom, strings.Join(lines, "\n"))
			}
			if !hasAction(targets, "ports.cancel") {
				t.Fatalf("%s in %dx%d has no footer action", kind, w, h)
			}
			for _, target := range targets {
				if target.X <= left || target.X+target.W > w-right-1 || target.Y <= top || target.Y+target.H > h-bottom-1 {
					t.Fatalf("hit target outside of centered modal: %+v", target)
				}
			}
		}
	}
}

func TestTerminalDefaultWaitsForSaveAndReturnsDirectly(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	if cmd := m.portsActivate("terminal.default"); cmd != nil || !m.ports.terminal.defaultEnabled || b.snapshot.TerminalDefault {
		t.Fatal("editing started a preference write")
	}
	m.closePorts()
	cmd := m.openNetworkConfig("terminal")
	m, _ = update(m, actionCmd(t, cmd)())
	if m.ports.terminal.defaultEnabled {
		t.Fatal("cancelling retained part of the draft")
	}
	m.portsActivate("terminal.default")
	cmd = m.portsActivate("ports.save")
	m = finishDirectSave(t, m, cmd)
	if !m.ports.applied || !b.snapshot.TerminalDefault || !m.ports.result.Changed {
		t.Fatal("applying the reviewed preference did not save it")
	}
}

func TestTerminalDefaultCanChangeWithDisabledMixedPort(t *testing.T) {
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}}
	b.getSettings = func(context.Context) (app.RuntimeSettings, error) {
		return app.RuntimeSettings{ControllerPort: 9097}, nil
	}
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate("terminal.default")
	cmd := m.preparePorts()
	m = finishDirectSave(t, m, cmd)
	if !m.ports.applied || !b.snapshot.TerminalDefault || m.ports.result.Settings.MixedPort != 0 {
		t.Fatal("preference change unexpectedly enabled the mixed listener")
	}
}
