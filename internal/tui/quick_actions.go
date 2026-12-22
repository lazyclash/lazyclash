package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/networkview"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	quickActionsForm = "quick-actions"
	quickActionRows  = 6
)

type quickActionsState struct {
	items    []quickAction // The choices shown on the last frame.
	selected int
}

type quickAction struct {
	id, label, detail string
	on                bool
	profile           string
}

func (a quickAction) kind() string {
	if a.id == "terminal.toggle" || a.id == overview.ProfileRefreshID {
		return "quick.run"
	}
	return "quick.jump"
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

// Only command names and fixed aliases are searchable. Details such as the
// current terminal status are for display and never enter the search index.
func (m *Model) quickActionMatches(o dashboardOptions) []quickAction {
	query := strings.ToLower(strings.TrimSpace(m.input.Value()))
	var items, writes []quickAction
	add := func(a quickAction, aliases string) {
		if query == "" {
			if len(items) == quickActionRows {
				return
			}
		} else if !strings.Contains(strings.ToLower(a.label+" "+aliases), query) {
			return
		} else if a.kind() == "quick.run" {
			// A broad query like "profile" should open the page before offering a write.
			writes = append(writes, a)
			return
		}
		items = append(items, a)
	}
	page := func(id, aliases string) {
		add(quickAction{id: "nav." + id, label: m.tr("quick.open", pageTitle(id, m.locale))}, id+" "+aliases)
	}

	page("logs", "日志 查看日志")
	page("rules", "规则")
	page("proxies", "代理 proxy")
	network := o.networkView()
	network.Overview = true // Reuse the compact status from the overview card.
	terminal := network.TerminalStatus()
	available := m.snapshot.Installed && !o.StateUnavailable
	if available || query != "" {
		mode := quickAction{id: "routing-mode", label: m.tr("quick.routing")}
		status := quickAction{id: networkview.TerminalDetails, label: m.tr("quick.terminal"), detail: terminal.Label()}
		if !available {
			// The corresponding pages remain accessible without a working core.
			mode.detail = m.tr("dashboard.sidebar.notInstalled")
			if o.StateUnavailable {
				mode.detail = m.tr("dashboard.sidebar.unavailable")
			}
			status.detail = mode.detail
		}
		add(mode, "出站策略 路由模式 routing mode outbound policy")
		add(status, "终端代理状态 terminal proxy status shell")
	}
	if o.overviewView(dashboardGeometry(o)).CanRefreshProfile() {
		add(quickAction{id: overview.ProfileRefreshID, label: m.tr("quick.refresh"), profile: m.snapshot.Applied},
			"刷新当前订阅 更新订阅 refresh current subscription update profile")
	}
	_, supported := m.backend.(terminalProxyBackend)
	if on, ok := terminal.Toggle.Intent(); available && supported && ok {
		label, aliases := m.tr("navigation.controls.disableTerminal"), "关闭终端代理 disable terminal proxy off"
		if on {
			label, aliases = m.tr("navigation.controls.enableTerminal"), "开启终端代理 enable terminal proxy on"
		}
		add(quickAction{id: "terminal.toggle", label: label, detail: m.tr("network.terminalConfig.state"), on: on}, aliases+" shell")
	}
	page("connections", "连接 活动连接")
	page("profiles", "订阅 subscription")
	page("settings", "设置 preferences")
	page("overview", "概览 首页 home dashboard")
	return append(items, writes...)
}

func (q *quickActionsState) move(delta int) {
	q.selected = max(0, min(q.selected+delta, len(q.items)-1))
}

func (m *Model) quickActionsInput(msg tea.Msg) tea.Cmd {
	changed, cmd := widget.UpdateText(&m.input, msg)
	if changed {
		m.quick.selected = 0
		m.hover = ""
	}
	return cmd
}

func (m *Model) quickActionsKey(k tea.KeyPressMsg) tea.Cmd {
	m.hover = ""
	switch k.String() {
	case "esc":
		m.closeQuickActions()
	case "up":
		m.quick.move(-1)
	case "down":
		m.quick.move(1)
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
	return m.tr("quick.keys", m.tr(m.quick.items[m.quick.selected].kind()))
}

func (m *Model) chooseQuickAction(id string) tea.Cmd {
	if m.busy || m.quitting || m.form != quickActionsForm || !m.targetVisible(id) {
		return nil
	}
	for _, action := range m.quick.items {
		if action.id == id {
			m.closeQuickActions()
			return m.applyQuickAction(action)
		}
	}
	return nil
}

func (m *Model) applyQuickAction(a quickAction) tea.Cmd {
	// A new observation must never invert the displayed intent or redirect
	// an update to a different subscription.
	switch a.id {
	case "terminal.toggle":
		if on, ok := m.navigationOptions().networkView().TerminalStatus().Toggle.Intent(); ok && on == a.on && m.snapshot.Installed {
			return m.terminalProxyAction(on)
		}
	case overview.ProfileRefreshID:
		if m.snapshot.Applied == a.profile && m.overviewFrame().CanRefreshProfile() {
			return m.refreshProfile(a.profile)
		}
	case networkview.TerminalDetails:
		m.showPageKeyboardFocus()
		m.navigate("settings")
		if m.snapshot.Installed && m.navigationOptions().networkView().CanConfigure() {
			m.focus = networkview.TerminalDetails
			m.revealSettingsFocus()
			return m.activate(networkview.TerminalDetails)
		}
	case "routing-mode":
		m.showPageKeyboardFocus()
		if !m.snapshot.Installed || !m.snapshotReady || m.snapshotStale {
			m.navigate("proxies")
			return nil
		}
		m.navigate("overview")
		modes, _ := m.overviewFrame().ModeControl()
		target := modes.Selected
		if !modes.Enabled(target) {
			target = "overview.card.dashboard.control.routingMode"
			for _, item := range modes.Items {
				if modes.Enabled(item.ID) {
					target = item.ID
					break
				}
			}
		}
		m.focusBodyControl(target)
	default:
		if page, ok := strings.CutPrefix(a.id, "nav."); ok {
			m.showPageKeyboardFocus()
			m.navigate(page)
		}
	}
	return nil
}
