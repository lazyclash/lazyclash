package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	quickActionsForm = "quick-actions"
	quickActionRows  = 6
	quickMode        = "quick.mode"
	quickMember      = "quick.member"
	quickDelay       = "quick.delay"
	quickCopy        = "quick.copy"

	quickModeAliases     = "切换路由模式 选择出站策略 routing mode outbound policy"
	quickTerminalAliases = "终端代理状态 终端状态 终端设置 terminal proxy status shell"
)

type quickActionsState struct {
	items    []quickAction // The choices shown on the last frame.
	selected int
	picker   *quickPicker
}

type quickAction struct {
	id, label, detail string
	value             string
	on                bool
}

func (a quickAction) kind() string {
	switch a.id {
	case quickMode, quickMember:
		return "quick.choose"
	case networkview.TerminalDetails:
		return "quick.view"
	}
	if strings.HasPrefix(a.id, "nav.") {
		return "quick.jump"
	}
	return "quick.run"
}

// Editors and overlays have already had first refusal in handleKey.
func (m *Model) canOpenQuickActions() bool {
	return m.inputLayer() == layerPage && !m.busy && !m.quitting &&
		!(m.inlineInstallFocused() && m.inlineInstallCompact())
}

func (m *Model) openQuickActions() tea.Cmd {
	m.tooltip.dismiss()
	m.hover, m.form = "", quickActionsForm
	m.input.Reset()
	m.input.EchoMode = textinput.EchoNormal
	m.input.Placeholder = m.tr("quick.search")
	return m.focusFormInput(formInputID)
}

func (m *Model) closeQuickActions() {
	m.form, m.hover, m.inputFocus = "", "", ""
	m.input.Blur()
	m.input.Reset()
	m.quick = quickActionsState{}
}

// Query only command names and fixed aliases here. The member picker has its
// own search, scoped to the single group whose name the user just saw.
func (m *Model) quickActionMatches(o dashboardOptions) []quickAction {
	query := strings.ToLower(strings.TrimSpace(m.input.Value()))
	var items, writes []quickAction
	add := func(a quickAction, aliases string) {
		if query != "" {
			if !strings.Contains(strings.ToLower(a.label+" "+aliases), query) {
				return
			}
			// Prefer a matching page or status over a write for broad queries.
			if a.kind() == "quick.run" {
				writes = append(writes, a)
				return
			}
		}
		items = append(items, a)
	}
	view := o.overviewView(dashboardGeometry(o))
	if modes := m.quickModes(view); len(modes.Items) > 1 {
		current := modes.Label()
		if !o.Snapshot.Service.Active {
			current = m.tr("quick.nextStart", current)
		}
		add(quickAction{id: quickMode, label: m.tr("quick.routing"), detail: current, value: modes.Value},
			quickModeAliases)
	}
	group, selectable := view.MemberGroup()
	proxies := m.proxyFrameFor(o)
	ready := group.Now != "" && proxies.Ready()
	if ready && selectable {
		add(quickAction{id: quickMember, label: m.tr("quick.member"), detail: layout.Clean(group.Name + " / " + group.Now), value: group.Name},
			"更换代理节点 切换节点 切换代理 change proxy node switch member")
	}

	network := o.networkView()
	network.Overview = true
	terminal := network.TerminalStatus()
	_, supported := m.backend.(terminalProxyBackend)
	on, toggle := terminal.Toggle.Intent()
	toggle = toggle && supported && o.Snapshot.Installed && !o.StateUnavailable
	if toggle {
		label, aliases := m.tr("navigation.controls.disableTerminal"), "关闭终端代理 disable terminal proxy off"
		if on {
			label, aliases = m.tr("navigation.controls.enableTerminal"), "开启终端代理 enable terminal proxy on"
		}
		add(quickAction{id: "terminal.toggle", label: label, detail: m.tr("network.terminalConfig.state") + " · " + terminal.Label(), on: on}, aliases+" shell")
	}
	if o.Snapshot.Installed && network.CanConfigure() && (!toggle || query != "") {
		add(quickAction{id: networkview.TerminalDetails, label: m.tr("quick.terminal"), detail: terminal.Label()},
			quickTerminalAliases)
	}
	if view.CanRefreshProfile() {
		name := layout.Clean(m.profileDisplayName(o.Snapshot.Applied))
		add(quickAction{id: overview.ProfileRefreshID, label: m.tr("quick.refresh"), detail: name, value: o.Snapshot.Applied},
			"刷新当前订阅 更新订阅 refresh current subscription update profile")
	}
	if ready && proxies.NodeHasTestAction(group.Name, group.Now) {
		add(quickAction{id: quickDelay, label: m.tr("quick.delay"), detail: layout.Clean(group.Now), value: group.Name},
			"测试当前代理延迟 测速 latency test delay ping")
	}
	if m.canCopyProxyAddress() {
		label := m.tr("quick.copy")
		if o.Snapshot.RuntimeSettings.ProxyUserCount > 0 {
			label = m.tr("quick.copyAuth")
		}
		add(quickAction{id: quickCopy, label: label, value: o.Snapshot.Generation}, "复制代理地址 copy proxy address url")
	}

	if query == "" {
		return items
	}
	page := func(id, aliases, fallback string) {
		var detail string
		if fallback != "" && (!o.Snapshot.Installed || o.StateUnavailable) {
			aliases += " " + fallback
			detail = m.tr("dashboard.sidebar.notInstalled")
			if o.StateUnavailable {
				detail = m.tr("dashboard.sidebar.unavailable")
			}
		}
		add(quickAction{id: "nav." + id, label: m.tr("quick.open", pageTitle(id, m.locale)), detail: detail}, id+" "+aliases)
	}
	page("logs", "日志 查看日志", "")
	page("rules", "规则", "")
	page("proxies", "代理 proxy", quickModeAliases)
	page("connections", "连接 活动连接", "")
	page("profiles", "订阅 subscription", "")
	page("settings", "设置 preferences", quickTerminalAliases)
	page("overview", "概览 首页 home dashboard", "")
	return append(items, writes...)
}

func (q *quickActionsState) move(delta int) {
	q.selected = max(0, min(q.selected+delta, len(q.items)-1))
}

// A completed probe or a fresh observation can insert or remove a row while
// the user is browsing. Follow the action, not the old screen coordinates.
func (q *quickActionsState) refresh(items []quickAction) {
	if len(q.items) != 0 {
		q.selected = max(0, slices.Index(items, q.items[q.selected]))
	}
	q.items = items
}

func (m *Model) quickActionsInput(msg tea.Msg) tea.Cmd {
	changed, cmd := widget.UpdateText(&m.input, msg)
	if changed {
		m.quick.selected, m.quick.items = 0, nil
		m.hover = ""
	}
	return cmd
}

func (m *Model) quickActionsKey(k tea.KeyPressMsg) tea.Cmd {
	m.hover = ""
	switch k.String() {
	case "esc":
		if m.quick.picker != nil {
			m.backToQuickActions()
		} else {
			m.closeQuickActions()
		}
	case "up":
		m.quick.move(-1)
	case "down":
		m.quick.move(1)
	case "pgup":
		m.quick.move(-quickActionRows)
	case "pgdown":
		m.quick.move(quickActionRows)
	case "enter":
		if !k.IsRepeat && len(m.quick.items) > 0 {
			return m.chooseQuickAction(m.quick.items[m.quick.selected].id)
		}
	default:
		return m.quickActionsInput(k)
	}
	return nil
}

func (m *Model) quickActionsHelp() string {
	if len(m.quick.items) == 0 {
		return m.tr("navigation.hints.dialogBack")
	}
	if m.quick.picker != nil {
		return m.tr("quick.pickerKeys")
	}
	return m.tr("quick.keys", m.tr(m.quick.items[m.quick.selected].kind()))
}

func (m *Model) chooseQuickAction(id string) tea.Cmd {
	if m.busy || m.quitting || m.form != quickActionsForm || !m.targetVisible(id) {
		return nil
	}
	for _, action := range m.quick.items {
		if action.id == id {
			if p := m.quick.picker; p != nil {
				return m.applyQuickChoice(p, action.value)
			}
			// Recheck the exact displayed intent, including the terminal direction
			// and profile ID, before closing the dialog or starting any work.
			if !slices.Contains(m.quickActionMatches(m.navigationOptions()), action) {
				m.closeQuickActions()
				return nil
			}
			return m.applyQuickAction(action)
		}
	}
	return nil
}

func (m *Model) applyQuickAction(a quickAction) tea.Cmd {
	switch a.id {
	case quickMode, quickMember:
		m.openQuickPicker(a)
		return nil
	case quickDelay:
		frame := m.proxyFrame()
		group, _ := m.overviewFrame().MemberGroup()
		m.closeQuickActions()
		cmd := frame.TestNode(group.Name, group.Now)
		if frame.NodeTestState(group.Name, group.Now) != "" {
			m.notifyNodeDelay(group.Now, m.tr("quick.testing"))
		}
		return tea.Batch(m.applyProxyFrame(frame), cmd)
	}

	m.closeQuickActions()
	switch a.id {
	case "terminal.toggle":
		return m.terminalProxyAction(a.on)
	case overview.ProfileRefreshID:
		return m.refreshProfile(a.value)
	case networkview.TerminalDetails:
		return m.openNetwork("terminal")
	case quickCopy:
		return m.copyAddressFromPage()
	default:
		if page, ok := strings.CutPrefix(a.id, "nav."); ok {
			m.showPageKeyboardFocus()
			m.navigate(page)
		}
	}
	return nil
}
