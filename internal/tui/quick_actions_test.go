package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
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
		m.dialogBounds.X < 20 || len(m.quick.items) == 0 || len(m.quick.items) > 6 {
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
		special(tea.KeyUp), paste("规则"), special(tea.KeyEnter))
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
	m.navigate("logs")
	m.focus = "logs.list"
	m, _ = update(m, quickKey(), paste("出站"), enter)
	if m.page != "logs" || m.quick.picker == nil || m.quick.items[m.quick.selected].value != "mode.global" ||
		!strings.Contains(ansi.Strip(m.screen), "Next start") || m.busy {
		t.Fatal("expected the saved mode in the inline picker without applying it", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEsc), special(tea.KeyEsc), quickKey(), paste("终端"))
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
	if m.page != "logs" || !m.network.Open || m.network.Kind != "terminal" || m.network.ReturnFocus != "logs.list" || b.starts != 0 || b.calls != 0 {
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

func quickLogsModel(t *testing.T) (Model, *proxiesPTYBackend) {
	t.Helper()
	m, b := proxiesModel(t, 120, 32)
	m.navigate("logs")
	m.focus = "logs.list"
	for i := range 60 {
		m.logs.Append(controller.LogEntry{Level: "info", Message: fmt.Sprintf("log line %02d", i)})
	}
	m.applyLogs(m.logs.Scroll(-15, m.logViewport()))
	m.layout()
	if !m.logs.Reading().Browsing || !strings.Contains(logReadingView(m), "log line") {
		t.Fatal("expected a pinned log viewport")
	}
	return m, b
}

func TestQuickActionsChooseInPlace(t *testing.T) {
	m, b := quickLogsModel(t)
	directionCleanup(t, &m)
	m.snapshot.Profiles = []string{m.snapshot.Applied}
	m.snapshot.ProfileDetails = profileFixtures(m.snapshot.Applied)
	m.snapshot.RuntimeSettings.MixedPort = 7897
	before := logReadingView(m)
	enter, esc := special(tea.KeyEnter), special(tea.KeyEsc)
	m, _ = update(m, quickKey())
	if len(m.quick.items) != 6 || m.quick.items[0].id != quickMode || m.quick.items[1].id != quickMember ||
		!m.targetVisible(quickDelay) || !m.targetVisible(quickCopy) || !m.targetVisible(overview.ProfileRefreshID) {
		t.Fatal("missing primary actions", ansi.Strip(m.screen))
	}
	for _, item := range m.quick.items {
		if strings.HasPrefix(item.id, "nav.") {
			t.Fatal("empty query duplicated the sidebar")
		}
	}
	m, _ = update(m, paste("JP 01"), enter)
	if len(m.quick.items) != 0 || m.quick.picker != nil {
		t.Fatal("member names leaked into command search")
	}
	m, _ = update(m, esc, quickKey(), paste("节点"), enter, paste("jp"), esc)
	if m.quick.picker != nil || m.input.Value() != "节点" || m.page != "logs" || b.selections != 0 || b.tests != 0 {
		t.Fatal("Esc did not restore the command filter")
	}
	m, _ = update(m, enter, tea.WindowSizeMsg{Width: 40, Height: 12}, paste("hk"), special(tea.KeyDown))
	assertScreen(t, m, 40, 12)
	if m.quick.picker == nil || m.View().Cursor == nil || m.quick.items[m.quick.selected].value != "HK 02" ||
		!strings.Contains(ansi.Strip(m.screen), "36") {
		t.Fatal("missing narrow picker, selected node or cached latency", ansi.Strip(m.screen))
	}
	m, cmd := update(m, enter)
	if m.form != "" || !m.busy || m.proxies.PendingGroup != "PROXY" || m.proxies.PendingNode != "HK 02" || b.selections != 0 {
		t.Fatal("member selection did not submit the observed group asynchronously")
	}
	m, _ = update(m, actionCmd(t, cmd)(), tea.WindowSizeMsg{Width: 120, Height: 32})
	if b.selections != 1 || b.tests != 0 || m.snapshot.Groups[0].Now != "HK 02" || m.page != "logs" ||
		m.focus != "logs.list" || logReadingView(m) != before {
		t.Fatalf("switching a node changed the reading view or triggered extra work: %s %s\n%s", m.page, m.focus, ansi.Strip(m.screen))
	}
	m, cmd = update(m, quickKey(), enter, paste("全局"), enter)
	if !m.busy || b.modes != 0 || m.notification.operation.Key != "mode.global" {
		t.Fatal("mode did not use the normal asynchronous action")
	}
	m, _ = update(m, actionCmd(t, cmd)())
	if b.modes != 1 || m.snapshot.Mode.Actual != "global" || m.page != "logs" || m.focus != "logs.list" || logReadingView(m) != before {
		t.Fatal("mode switch moved away from the pinned logs")
	}
}

func TestQuickActionsRejectStaleMemberAndReadOnlyGroup(t *testing.T) {
	m, b := quickLogsModel(t)
	directionCleanup(t, &m)
	enter := special(tea.KeyEnter)
	m, _ = update(m, quickKey(), special(tea.KeyDown), enter, paste("jp"))
	if m.quick.picker == nil || len(m.quick.items) != 1 {
		t.Fatal("expected a filtered group picker")
	}
	m.snapshot.Generation = "replacement"
	m, _ = update(m, enter)
	if m.busy || b.selections != 0 || m.proxies.PendingNode != "" {
		t.Fatal("committed a choice against a replacement directory")
	}
	m.overview.Group = "AUTO"
	m, _ = update(m, quickKey())
	if m.targetVisible(quickMember) || !m.targetVisible(quickDelay) {
		t.Fatal("an automatic group can be tested but not manually switched", ansi.Strip(m.screen))
	}
}

func TestQuickActionsTestOnlyCurrentMember(t *testing.T) {
	m, backend := quickLogsModel(t)
	directionCleanup(t, &m)
	defer func() { m.proxies.CloseTests() }()
	b := &proxyNodeDelayFixture{proxiesPTYBackend: backend}
	m.backend = b
	m.proxies.InvalidateDirectory(false)
	m.snapshot.RuntimeSettings.MixedPort = 7897
	m.overview.Group = "AUTO"
	before := logReadingView(m)
	m, _ = update(m, quickKey(), paste("测速"))
	if !m.targetVisible(quickDelay) || b.release != nil || !strings.Contains(ansi.Strip(m.screen), "HK 02") {
		t.Fatal("search started a probe or did not identify the current member", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.form != "" || m.busy || len(m.proxies.Latency.Runs) != 1 || b.release == nil {
		t.Fatal("expected one nonblocking single-member probe")
	}
	m, _ = update(m, quickKey(), paste("latency"), special(tea.KeyEnter))
	if m.targetVisible(quickDelay) || len(m.proxies.Latency.Runs) != 1 {
		t.Fatal("a pending test was submitted twice")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, special(tea.KeyPgDown))
	if m.quick.items[m.quick.selected].id != quickCopy {
		t.Fatal("expected to highlight the action after the pending probe")
	}
	completeProxyNodeFixture(t, &m, b)
	if !m.targetVisible(quickDelay) || m.quick.items[m.quick.selected].id != quickCopy {
		t.Fatal("restoring the test action changed the highlighted command")
	}
	m, _ = update(m, special(tea.KeyEsc))
	if len(b.calls) != 1 || b.calls[0].group != "AUTO" || b.calls[0].node != "HK 02" ||
		m.proxyFrame().CachedDelayLabel("AUTO", "HK 02") != "57" || !strings.Contains(ansi.Strip(m.screen), "57 ms") ||
		m.page != "logs" || m.focus != "logs.list" || logReadingView(m) != before {
		t.Fatal("latency did not reach the page and shared cache", b.calls, ansi.Strip(m.screen))
	}
}

func TestQuickActionsCopyUsesOriginalAccountPicker(t *testing.T) {
	b := &fakeBackend{snapshot: settingsTestSnapshot()}
	b.snapshot.RuntimeSettings.ProxyUserCount = 2
	reads := 0
	b.getProxyAuth = func(context.Context) (app.ProxyAuthSettings, error) {
		reads++
		return app.ProxyAuthSettings{Usernames: []string{"phone", "desktop"}}, nil
	}
	m := ready(b)
	directionCleanup(t, &m)
	m.navigate("logs")
	m.focus = "logs.list"
	m, _ = update(m, quickKey(), paste("复制代理地址"))
	if reads != 0 || !strings.Contains(ansi.Strip(m.screen), "Copy credentials") {
		t.Fatal("credential copy needs an explicit label and no early account lookup", ansi.Strip(m.screen))
	}
	m, cmd := update(m, special(tea.KeyEnter))
	if !m.busy || cmd == nil {
		t.Fatal("missing asynchronous account lookup")
	}
	m, _ = update(m, cmd())
	if !m.network.Open || m.network.Kind != "copyProxy" || m.network.ReturnFocus != "logs.list" || reads != 1 {
		t.Fatal("did not use the existing account chooser on Logs", ansi.Strip(m.screen))
	}
	m, _ = update(m, special(tea.KeyEsc))
	if m.page != "logs" || m.focus != "logs.list" || m.network.Open {
		t.Fatal("account picker lost its opener")
	}
	m.snapshot.RuntimeSettings.ProxyUserCount = 0
	m, cmd = update(m, quickKey(), paste("copy"), special(tea.KeyEnter))
	want := m.snapshot.RuntimeSettings.ProxyAddress("")
	if m.page != "logs" || m.focus != "logs.list" || actionCmd(t, cmd)() != tea.SetClipboard(m.locale.ProxyAddress(want))() {
		t.Fatal("plain address copy did not use the configured proxy")
	}
}
