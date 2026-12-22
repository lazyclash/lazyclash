package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/proxy/shellproxy"
	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

func quickKey() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl} }

func TestQuickActionsNavigateAndRestoreFocus(t *testing.T) {
	m := ready(hostTUNBackend())
	directionCleanup(t, &m)
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 32}, key("7"), special(tea.KeyTab))
	focus, scroll := m.focus, m.scroll
	m, _ = update(m, quickKey())
	if m.form != quickActionsForm || m.View().Cursor == nil || !m.input.Focused() ||
		m.dialogBounds.X < 20 || len(m.quick.items) < 4 || len(m.quick.items) > 6 {
		t.Fatal("missing floating, focused palette", ansi.Strip(m.screen))
	}
	m, _ = update(m, key("q"), key("1"), paste("jk"), special(tea.KeyDown), special(tea.KeyEnter))
	if m.input.Value() != "q1jk" || m.quitting || m.form != quickActionsForm || len(m.quick.items) != 0 ||
		!strings.Contains(ansi.Strip(m.screen), m.tr("quick.empty")) {
		t.Fatal("a shortcut or Enter escaped an empty result set")
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.form != "" || m.page != "settings" || m.focus != focus || m.scroll != scroll || m.input.Focused() {
		t.Fatalf("Esc lost the opener: %s %s %d", m.page, m.focus, m.scroll)
	}
	m, _ = update(m, quickKey(), special(tea.KeyDown), key("日"), key("志"))
	if m.quick.selected != 0 || len(m.quick.items) != 1 || m.View().Cursor == nil {
		t.Fatal("Chinese input did not refilter the English UI")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.page != "logs" || m.form != "" {
		t.Fatal("expected Logs")
	}
	m, _ = update(m, key("/"), key("a"), quickKey())
	if !m.logs.Editing() || m.form != "" {
		t.Fatal("palette took Ctrl+K from a page editor")
	}
}

func TestQuickActionsNarrowAndRulesRead(t *testing.T) {
	m := ready(hostTUNBackend())
	directionCleanup(t, &m)
	m.locale = i18n.New(i18n.Chinese)
	m, _ = update(m, quickKey(), paste("PrOxY"), tea.WindowSizeMsg{Width: 36, Height: 8})
	assertScreen(t, m, 36, 8)
	if m.View().Cursor == nil || !strings.Contains(ansi.Strip(m.screen), "打开代理页") {
		t.Fatal("resize lost the query, action or cursor", ansi.Strip(m.screen))
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, special(tea.KeyDown),
		special(tea.KeyDown), special(tea.KeyUp), special(tea.KeyEnter))
	if m.page != "rules" || m.form != "" {
		t.Fatal("arrow selection did not open Rules")
	}
	generation := m.rules.Generation
	m, _ = update(m, quickKey(), paste("规则"), special(tea.KeyEsc))
	if m.rules.Generation != generation {
		t.Fatal("closing the palette started an extra rules read")
	}
}

func TestQuickActionsRoutingAndTerminalConfirmation(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "off", Shell: "bash"}
	b.snapshot.Mode.Desired = "global"
	m := ready(b.fakeBackend)
	m.backend = b
	directionCleanup(t, &m)
	enter := special(tea.KeyEnter)
	m, _ = update(m, key("7"), quickKey(), paste("出站"), enter)
	if m.page != "overview" || m.focus != "mode.global" || !m.targetVisible(m.focus) || m.busy {
		t.Fatal("expected focus on the existing selector without applying a mode", m.focus)
	}
	m, _ = update(m, quickKey(), paste("终端"))
	if !m.targetVisible(networkview.TerminalDetails) || !m.targetVisible("terminal.toggle") ||
		!strings.Contains(ansi.Strip(m.screen), "Enable terminal proxy · This terminal") {
		t.Fatal("missing status or scoped enable action", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyDown), tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
	if m.form != quickActionsForm {
		t.Fatal("repeated Enter activated the switch")
	}
	m, _ = update(m, enter, quickKey())
	if m.form != terminalForm || m.terminalPrompt.focus != "terminalPrompt.cancel" || b.starts != 0 || b.calls != 0 {
		t.Fatal("bypassed or replaced the start confirmation")
	}
	m, _ = update(m, enter, quickKey(), paste("terminal"), enter)
	if m.page != "settings" || !m.network.Open || m.network.Kind != "terminal" || b.starts != 0 || b.calls != 0 {
		t.Fatal("status must open the existing terminal settings without toggling")
	}
}

func TestQuickActionsTerminalUsesObservedIntent(t *testing.T) {
	b := &terminalBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.TerminalProxy = shellproxy.Status{State: "pending", Desired: true}
	m := ready(b.fakeBackend)
	m.backend = b
	directionCleanup(t, &m)
	m, _ = update(m, key("4"), quickKey(), paste("disable"))
	if !m.targetVisible("terminal.toggle") {
		t.Fatal("the saved request should be cancellable")
	}
	m.snapshot.TerminalProxy = shellproxy.Status{State: "off"}
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || m.form == terminalForm || b.calls != 0 {
		t.Fatal("a newer observation inverted the displayed action")
	}
	m.snapshot.TerminalProxy = b.snapshot.TerminalProxy
	m, cmd := update(m, quickKey(), paste("关闭终端代理"), special(tea.KeyEnter))
	if !m.busy || b.calls != 0 || m.notification.operation.Key != "terminal-proxy" {
		t.Fatal("expected the existing asynchronous terminal job")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.calls != 1 || b.starts != 0 || m.snapshot.TerminalProxy.Desired {
		t.Fatal("disable did not follow the normal snapshot flow")
	}
	m.snapshot.TerminalProxy = shellproxy.Status{State: "unsupported"}
	m, _ = update(m, quickKey(), paste("terminal"))
	if m.targetVisible("terminal.toggle") || !m.targetVisible(networkview.TerminalDetails) {
		t.Fatal("unsupported terminals should only link to details")
	}
}

func TestQuickActionsRefreshOnlyCurrentProfile(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Profiles = []string{"other", "current"}
	b.snapshot.ProfileDetails = profileFixtures("other", "current")
	b.snapshot.Applied = "current"
	var refreshed []string
	b.refresh = func(_ context.Context, name string) error {
		refreshed = append(refreshed, name)
		return nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m, _ = update(m, key("7"), quickKey(), paste("订阅"))
	if len(m.quick.items) != 2 || m.quick.items[0].id != "nav.profiles" {
		t.Fatal("broad subscription query should prefer navigation over refresh")
	}
	m, _ = update(m, special(tea.KeyEsc), quickKey(), paste("刷新"))
	if !m.targetVisible(overview.ProfileRefreshID) {
		t.Fatal("current subscription was missing")
	}
	m.snapshot.Applied = "other"
	m, _ = update(m, special(tea.KeyEnter))
	if m.busy || len(refreshed) != 0 {
		t.Fatal("update followed a changed subscription")
	}
	m.snapshot.Applied = "current"
	m, cmd := update(m, quickKey(), paste("refresh"), special(tea.KeyEnter))
	if !m.busy || len(refreshed) != 0 {
		t.Fatal("expected the existing asynchronous update")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if len(refreshed) != 1 || refreshed[0] != "current" || m.page != "settings" {
		t.Fatalf("unexpected profile refresh %v", refreshed)
	}
	m.snapshot.Applied = "default"
	m, _ = update(m, quickKey(), paste("refresh"), special(tea.KeyEnter))
	if m.form != quickActionsForm || m.busy || m.targetVisible(overview.ProfileRefreshID) {
		t.Fatal("default profile exposed a refresh action")
	}
}
