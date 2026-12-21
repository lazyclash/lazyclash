package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type pageViewState struct {
	scroll               int
	focus                string
	profile, group, node string
}

func (m *Model) rememberPageView() {
	// Inspector controls have their own focus. Remember the underlying list.
	if m.page == "connections" && (m.connections.Detail != nil || m.connections.Confirming) {
		return
	}
	// Search results are temporary. Keep the underlying navigation position
	// available when search is closed while the sidebar owns focus.
	if m.page == "proxies" && m.proxies.SearchReturn != nil {
		return
	}
	if m.pageViews == nil {
		m.pageViews = make(map[string]pageViewState)
	}
	state := m.pageViews[m.page]
	state.scroll = m.scroll
	if m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") && !strings.HasPrefix(m.focus, "notification.") {
		state.focus = m.focus
		state.profile, state.group, state.node = "", "", ""
		if _, index, ok := profiles.CardAction(m.focus); m.page == "profiles" && ok {
			if ids := profileview.IDs(m.snapshot.Profiles); index < len(ids) {
				state.profile = ids[index]
			}
		}
		if m.page == "proxies" && !m.proxyFrame().Direct() {
			identity := m.proxyFrame().FocusIdentity()
			state.group, state.node = identity.Group, identity.Node
		}
	}
	m.pageViews[m.page] = state
}

// Browsing changes the page while retaining ownership of the navigation keys.
func (m *Model) browsePage(page string) {
	m.settings.Shortcut = ""
	if m.providersOpen {
		m.closeProviders()
	}
	m.sidebar.reveal = true
	if page != m.page {
		m.scene.firstImport = false
		m.proxies.StopTests()
		if m.page == "proxies" {
			m.closeProxySearches()
		}
		m.rememberPageView()
		m.blurInlineInput()
		m.dismissMenu()
		m.blurPageEditors()
		m.rules.Stop()
		m.page = page
		m.scroll = m.pageViews[page].scroll
		m.checkRuleReturn(false)
		m.hover = ""
	}
	m.focus = "nav." + page
}

func (m *Model) returnToNavigation() {
	m.pagePointer = ""
	if m.providersOpen {
		m.closeProviders()
	}
	m.rememberPageView()
	m.blurInlineInput()
	m.blurPageEditors()
	m.sidebar.reveal = true
	if dashboardGeometry(m.dashboardOptions()).Sidebar {
		m.focus = "nav." + m.page
	} else {
		m.focus = "menu"
		m.sidebarOpen = false
	}
}

func (m *Model) navigationOptions() dashboardOptions {
	o := m.dashboardOptions()
	o.Snapshot, o.Focus, o.Hover = m.snapshot, m.focus, m.hover
	o.pointerFocus = m.pagePointer
	o.StateUnavailable = !m.snapshotReady || m.snapshotStale
	if !m.snapshotReady && (m.page == "overview" || m.page == "settings") {
		o.initialSnapshot = m.initialSnapshotState()
		if o.initialSnapshot.Error {
			o.initialSnapshot.Title = m.tr("dashboard.snapshot.failed")
			o.initialSnapshot.InlineAction = true
		}
	}
	o.Runtime, o.RuntimeReceived, o.RuntimePending = m.runtime.snapshot, m.runtime.received, m.runtime.pending
	return o
}

// Keyboard targets include controls outside the visible viewport. Mouse targets
// remain clipped by renderDashboard and never include the logical containers.
func (m *Model) contentTargets() []layout.Region {
	return m.frameTargets(&dashboardFrame{})
}

func (m *Model) frameTargets(cache *dashboardFrame) []layout.Region {
	o := m.navigationOptions()
	g := dashboardGeometry(o)
	width := g.Width
	switch m.page {
	case "overview", "settings":
		if o.InlineInstall {
			return m.inlineInstallCard(o, width).Targets
		}
		o.tooltips = &m.tooltip
		o.settingsPointerFocus = m.settings.PointerFocus
		return cache.keyboardTargets(o, g)
	case "connections":
		return m.connectionTargets(width)
	case "rules":
		return m.rulesView().Targets(width)
	case "profiles":
		return m.profileView().Targets(width)
	case "proxies":
		return m.proxyFrame().Targets(width, false)
	default:
		_, targets := m.pageBody(width)
		return targets
	}
}

func (m *Model) fixedContentTargets() []layout.Region {
	o := m.dashboardOptions()
	if o.BodyTopRows == 0 {
		return nil
	}
	g := dashboardGeometry(o)
	var b layout.Block
	switch m.page {
	case "proxies":
		b = m.proxyFrameFor(o).FixedToolbar()
	case "rules":
		b = m.ruleFrame(g.Width, g.Height, o.BodyTopRows).Toolbar(g.Width, o.BodyTopRows)
	case "connections":
		b = m.connectionView().Toolbar(g.Width, o.BodyTopRows)
	case "logs":
		b = m.logs.Toolbar(g.Width, o.BodyTopRows, m.logControls())
	}
	for i := range b.Targets {
		b.Targets[i].X += g.X
		b.Targets[i].Y += g.ContentY
	}
	return b.Targets
}

func (m *Model) restoredContentFocus(state pageViewState) string {
	if state.profile != "" {
		prefix, previous, ok := profiles.CardAction(state.focus)
		ids := profileview.IDs(m.snapshot.Profiles)
		if !ok || len(ids) == 0 {
			return ""
		}
		if index := slices.Index(ids, state.profile); index >= 0 {
			return prefix + strconv.Itoa(index)
		}
		// Never transfer a removed subscription's action to its successor.
		return "profile." + strconv.Itoa(min(previous, len(ids)-1))
	}
	if state.group != "" {
		return m.proxyFrame().RestoreFocus(state.proxyBookmark())
	}
	return state.focus
}

func (m *Model) enterContent() {
	m.sidebarOpen = false
	targets := m.contentTargets()
	state := m.pageViews[m.page]
	remembered := m.restoredContentFocus(state)
	if m.page == "overview" && remembered == "network.configure" && !m.navigationOptions().networkView().CanConfigure() {
		remembered = "overview.card.dashboard.overview.network"
	}
	if m.page == "overview" && m.inlineInstallVisible() {
		if m.completedInstall != nil {
			remembered = m.installResultFocus()
		} else if m.wizard.Step == core.Confirm && m.wizard.Focus == "back" {
			// Preflight may have discovered an existing core while the user was away.
			remembered = "setup.back"
		} else if m.wizard.Step == core.Source && m.wizard.Problem != "" && remembered == "setup.install" {
			remembered = "setup.resolve"
		}
	}
	chosen := ""
	if remembered == "content" && (m.page != "settings" || len(targets) == 0) ||
		remembered == profileGlobalOverrideAction && m.pageHeader().enabled(remembered) {
		chosen = remembered
	}
	for _, target := range targets {
		if target.ID == remembered {
			chosen = remembered
			break
		}
	}
	for _, target := range m.fixedContentTargets() {
		if target.ID == remembered {
			chosen = remembered
			break
		}
	}
	if chosen == "" {
		switch m.page {
		case "overview":
			if !m.snapshotReady {
				if m.initialSnapshotState().Error {
					chosen = "snapshot.retry"
				}
				break
			}
			if m.inlineInstallVisible() {
				chosen = "setup.install"
				if m.wizard.Step == core.Source && m.installPlatformUnavailable() {
					chosen = "content"
				} else if m.wizard.Step == core.Installing {
					chosen, m.scroll = "content", 0
				} else if m.wizard.Step == core.Result {
					chosen = m.installResultFocus()
					if m.wizard.Problem != "" {
						chosen = "setup.retry"
					}
				} else if m.wizard.Step == core.Confirm && m.wizard.Plan.BlockedReason != "" {
					chosen = "setup.back"
				} else if m.wizard.Step == core.Source && m.wizard.Problem != "" {
					chosen = "setup.resolve"
				}
				break
			}
			if overviewSetupVisible(m.navigationOptions()) {
				chosen = "core.install"
				break
			}
			for _, target := range targets {
				if strings.HasPrefix(target.ID, "overview.card.") {
					chosen = target.ID
					break
				}
			}
		case "logs":
			chosen = "logs.list"
		case "profiles":
			ids := profileview.IDs(m.snapshot.Profiles)
			if len(ids) == 0 && m.snapshotReady {
				chosen = "profiles.create"
				if m.profilesNeedCore() {
					chosen = m.profileInstallFocus()
				}
				break
			}
			// The action may have disappeared, e.g. a successful retry.
			if i := slices.Index(ids, state.profile); i >= 0 {
				chosen = "profile." + strconv.Itoa(i)
				break
			}
			for i, name := range ids {
				if name == m.snapshot.Applied {
					chosen = "profile." + strconv.Itoa(i)
					break
				}
			}
			if chosen == "" {
				for _, target := range targets {
					if listTarget(target.ID) {
						chosen = target.ID
						break
					}
				}
			}
		case "connections":
			if m.connections.Selected != "" {
				chosen = "connection." + m.connections.Selected
			}
		case "rules":
			chosen = m.rules.SelectedID(m.coreListIdle())
		case "proxies":
			for _, target := range targets {
				if listTarget(target.ID) {
					chosen = target.ID
					break
				}
			}
		case "settings":
			if len(targets) > 0 {
				chosen = targets[0].ID
			}
		}
	}
	if chosen == "" {
		chosen = "content"
	}
	m.focus = chosen
	if chosen == "profiles.url" {
		m.profilesUI.Editing = true
		m.profilesUI.URL.Focus()
	}
	for _, target := range targets {
		if target.ID == chosen {
			if chosen == remembered && strings.HasPrefix(chosen, "rule.") {
				height := dashboardGeometry(m.dashboardOptions()).Height
				if target.Y < m.scroll+height && target.Y+target.H > m.scroll {
					// A partly visible expanded rule still marks the saved position.
					break
				}
			}
			m.revealBodyTarget(target)
			break
		}
	}
	m.rememberPageView()
}

// Reveal just the control, so selecting a tab keeps a manually scrolled
// settings card in place when the tab and underline are already visible.
func (m *Model) focusBodyControl(id string) {
	m.focus = id
	if hit, ok := m.contentTarget(id); ok {
		m.revealBodyTarget(hit)
	}
}

func (m *Model) revealContentFocus() {
	if m.providersOpen || m.form != "" || m.wizard.Open || m.downloads.Open || m.network.Open || m.notification.Panel.Open || m.sidebarOpen {
		return
	}
	if m.menu.IsOpen() && !m.routeMenuOpen() && !m.menu.SelectOpen(settingsSectionsID) {
		return
	}
	if m.page == "settings" {
		m.revealSettingsFocus()
		return
	}
	if target, ok := m.contentTarget(m.focus); ok {
		m.revealBodyTarget(target)
	}
}

// Resolving one scrolled control should not allocate a target for every
// member of a directory. Keep the full order for explicit Tab traversal.
func (m *Model) contentTarget(id string) (layout.Region, bool) {
	switch m.page {
	case "profiles":
		return m.profileView().Target(dashboardGeometry(m.navigationOptions()).Width, id)
	case "connections":
		width := dashboardGeometry(m.navigationOptions()).Width
		list := m.filteredConnections()
		leading := m.connectionBodyPrefix(width, len(list) > 0)
		return m.connectionListView().Target(leading, list, width, id, m.connections.SelectedIndex)
	case "proxies":
		frame := m.proxyFrame()
		frame.Focus = id
		return frame.FocusTarget()
	}
	for _, hit := range m.contentTargets() {
		if hit.ID == id {
			return hit, true
		}
	}
	return layout.Region{}, false
}

func (m *Model) segmentNavigation(key string) bool {
	if m.sidebarOpen || m.busy || m.quitting {
		return false
	}
	var step int
	switch key {
	case "left", "h":
		step = -1
	case "right", "l":
		step = 1
	default:
		return false
	}
	var control widget.Segmented
	switch {
	case m.page == "overview" && (strings.HasPrefix(m.focus, "mode.") || m.focus == overview.ReapplyModeID):
		control, _ = m.overviewFrame().ModeControl()
	case m.page == "proxies" && strings.HasPrefix(m.focus, "mode."):
		control = m.proxyFrame().ModeControl()
	case m.page == "connections" && (m.focus == "conn.active" || m.focus == "conn.closed"):
		control = m.connectionView().Tabs()
	default:
		return false
	}
	next := control.NextFocus(step)
	if next == "" {
		return false
	}
	m.focus, m.hover = next, ""
	if !slices.ContainsFunc(m.targets, func(hit layout.Region) bool { return hit.ID == next }) {
		m.revealContentFocus()
	}
	return true
}

func (m *Model) contentNavigationKey(k tea.KeyPressMsg) bool {
	if m.overviewScrollKey(k) {
		return true
	}
	if m.page == "overview" && isRoutePicker(m.focus) && !m.busy && (k.String() == "up" || k.String() == "down") {
		m.activate(m.focus)
		return true
	}
	if strings.HasPrefix(m.focus, "overview.card.") {
		switch k.String() {
		case "enter", "space", " ":
			m.enterOverviewCard()
			return true
		}
		cards := m.overviewCards()
		current := 0
		for i, card := range cards {
			if card.ID == m.focus {
				current = i
				break
			}
		}
		next := current
		switch k.String() {
		case "down", "j":
			next = min(len(cards)-1, current+1)
		case "up", "k":
			next = max(0, current-1)
		case "home":
			next = 0
		case "end":
			next = len(cards) - 1
		default:
			return false
		}
		if len(cards) > 0 {
			m.focus = cards[next].ID
			m.revealBodyTarget(cards[next])
		}
		return true
	}
	if m.focus == "content" {
		switch k.String() {
		case "enter", "space", " ":
			return true
		case "down", "j":
			for _, target := range m.contentTargets() {
				if listTarget(target.ID) {
					m.focus = target.ID
					if strings.HasPrefix(target.ID, "connection.") {
						m.connections.Selected = strings.TrimPrefix(target.ID, "connection.")
					}
					if strings.HasPrefix(target.ID, "rule.") {
						m.selectRule(target.ID)
					}
					m.revealBodyTarget(target)
					return true
				}
			}
		}
	}
	return false
}

func (m *Model) overviewCardPage() overview.PageLayout {
	o := m.navigationOptions()
	if o.InlineInstall || overviewSetupVisible(o) {
		return overview.PageLayout{}
	}
	g := dashboardGeometry(o)
	return o.overviewView(g).Page(g.Width)
}

func (m *Model) overviewCards() []layout.Region {
	return m.overviewCardPage().Cards
}

func (m *Model) enterOverviewCard() {
	page := m.overviewCardPage()
	for _, card := range page.Cards {
		if card.ID != m.focus {
			continue
		}
		for _, target := range page.FocusTargets() {
			if strings.HasPrefix(target.ID, "overview.card.") {
				continue
			}
			if target.X >= card.X && target.X < card.X+card.W && target.Y >= card.Y && target.Y < card.Y+card.H {
				m.focus = target.ID
				m.revealBodyTarget(target)
				return
			}
		}
	}
}

func (m *Model) decorateContentFocus(g frame.Geometry, overlays []notice.Overlay, cards []layout.Region) {
	if m.pagePointer.Keyboard(m.focus) == "" {
		return
	}
	covered := func(x, y int) bool {
		for _, overlay := range overlays {
			b := overlay.Bounds
			if x >= b.X && x < b.X+b.W && y >= b.Y && y < b.Y+b.H {
				return true
			}
		}
		return false
	}
	if m.focus == "content" {
		if g.X == 0 || m.page == "proxies" || m.page == "rules" || m.page == "connections" {
			return
		}
		rows := strings.Split(m.screen, "\n")
		x := g.X - 1
		if !covered(x, g.Y) {
			layout.PutRows(rows, x, g.Y, theme.Render(widget.IconFocus, theme.Focus, theme.Background, false), m.width)
		}
		m.screen = strings.Join(rows, "\n")
		return
	}
	if !strings.HasPrefix(m.focus, "overview.card.") {
		return
	}
	rows := strings.Split(m.screen, "\n")
	outline := func(x, y int, value string) {
		width := ansi.StringWidth(value)
		for offset := 0; offset < width; {
			if covered(x+offset, y) {
				offset++
				continue
			}
			start := offset
			for offset < width && !covered(x+offset, y) {
				offset++
			}
			part := ansi.Cut(value, start, offset)
			layout.PutRows(rows, x+start, y, theme.Render(part, theme.Focus, theme.Panel, false), m.width)
		}
	}
	for _, card := range cards {
		if card.ID != m.focus {
			continue
		}
		for row := 0; row < card.H; row++ {
			y := g.Y + card.Y + row - m.scroll
			if y < g.Y || y >= g.Y+g.Height {
				continue
			}
			x := g.X + card.X
			if row == 0 {
				outline(x, y, "┌"+strings.Repeat("─", card.W-2)+"┐")
			} else if row == card.H-1 {
				outline(x, y, "└"+strings.Repeat("─", card.W-2)+"┘")
			} else {
				outline(x, y, "│")
				outline(x+card.W-1, y, "│")
			}
		}
	}
	m.screen = strings.Join(rows, "\n")
}

func (m *Model) requestQuit() tea.Cmd {
	m.stopInlineVersionCheck()
	m.dismissMenu()
	m.overview.Stop()
	m.providers.Stop()
	m.proxies.CloseTests()
	m.stopRuntime()
	m.rules.Stop()
	m.stopCoreStatus()
	m.quitting = true
	if m.busy {
		m.cancelTask(true)
		return nil
	}
	if m.keyHints.pending {
		return nil
	}
	return tea.Quit
}

func (m *Model) repairPageFocus(cache *dashboardFrame) {
	if m.page == "connections" && (m.connections.Detail != nil || m.connections.Confirming) || m.providersOpen || m.form != "" || m.wizard.Open || m.downloads.Open || m.network.Open || m.notification.Panel.Open || m.menu.IsOpen() {
		return
	}
	if m.page == "connections" && !m.canSortConnections() {
		m.resizeConnectionSortFocus()
	}
	if m.focus == "setup.details" && !m.installSceneAvailable() {
		m.focus = "content"
	}
	state := m.pageViews[m.page]
	if state.profile != "" && state.focus == m.focus && m.restoredContentFocus(state) != m.focus {
		// Resolve before checking the numeric target: the old slot may still
		// exist while the subscription and its controls moved off screen.
		m.enterContent()
		return
	}
	if !m.busy && (m.focus != "content" || m.page == "settings") && m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") && !strings.HasPrefix(m.focus, "notification.") {
		// A preference save disables activation while the originating control keeps focus.
		valid := m.pageHeader().enabled(m.focus) || m.page == "settings" && m.focus == "key-hints.toggle" && m.keyHints.pending
		if m.page == "overview" && m.focus == "setup.install" && m.inlineVersionCtx != nil {
			valid = true
		}
		switch {
		case m.page == "proxies" && listTarget(m.focus):
			valid = m.proxyFrame().ListFocusValid()
		case m.page == "connections":
			valid = valid || m.connectionFocusValid()
		case m.page == "rules":
			valid = valid || m.rulesView().FocusValid()
		case m.page == "profiles":
			if !valid {
				_, valid = m.contentTarget(m.focus)
			}
		default:
			for _, target := range append(m.frameTargets(cache), m.fixedContentTargets()...) {
				if target.ID == m.focus {
					valid = true
					break
				}
			}
		}
		if !valid {
			// Stay in Core Management without transferring focus from Start to Restart.
			if m.page == "settings" && (m.focus == "start" || m.focus == "restart" || m.focus == settings.AutostartID) {
				if _, ok := m.contentTarget("install"); ok {
					m.focusBodyControl("install")
					return
				}
			}
			if m.page == "overview" && (isRoutePicker(m.focus) || m.focus == overview.ReapplyModeID) {
				m.focus = "overview.card.dashboard.control.routingMode"
				m.revealContentFocus()
				return
			}
			m.enterContent()
			return
		}
	}
	if state.focus != m.focus || state.group == "" {
		return
	}
	restored := m.restoredContentFocus(state)
	if restored != "" {
		m.focus = restored
		return
	}
	// The focused object was removed; prefer the nearest surviving list item.
	list := []layout.Region{}
	for _, target := range m.contentTargets() {
		if listTarget(target.ID) {
			list = append(list, target)
		}
	}
	index := 0
	fmt.Sscanf(state.focus, "group.%d", &index)
	m.focus = "content"
	if len(list) > 0 {
		m.focus = list[min(max(0, index), len(list)-1)].ID
	}
}

func (m *Model) navigate(page string) {
	m.browsePage(page)
	m.enterContent()
}

func (m *Model) cycleFocus(delta int) {
	if m.providersOpen {
		frame := m.providerFrame()
		frame.CycleFocus(delta)
		m.applyProviderFrame(frame, nil)
		return
	}
	targets, body := m.tabTargets()
	if len(targets) == 0 {
		return
	}
	current := slices.IndexFunc(targets, func(r layout.Region) bool { return r.ID == m.focus })
	// Starting a job removes disabled toolbar actions. Traverse from their
	// place immediately after the address field, not the end of the library.
	if current < 0 && m.page == "profiles" && m.busy && (m.focus == "profiles.add" || m.focus == "profiles.create") {
		current = slices.IndexFunc(targets, func(r layout.Region) bool { return r.ID == "profiles.url" })
		if current >= 0 && delta < 0 {
			current++
		}
	}
	previous := m.focus
	m.focus = targets[widget.NextFocusIndex(current, len(targets), delta < 0)].ID
	if !m.inlineInputActive() {
		m.blurInlineInput()
	}
	if strings.HasPrefix(m.focus, "nav.") {
		m.sidebar.reveal = true
	}
	if strings.HasPrefix(m.focus, "notification.") && !strings.HasPrefix(previous, "notification.") {
		m.notification.restoreFocus = previous
	}
	if m.focus == "profiles.url" {
		m.profilesUI.Editing = true
		m.profilesUI.URL.Focus()
	} else {
		m.profilesUI.Blur()
	}
	if strings.HasPrefix(m.focus, "connection.") {
		m.connections.Selected = strings.TrimPrefix(m.focus, "connection.")
		m.reconcileConnections()
	}
	if m.focus != "menu" && !strings.HasPrefix(m.focus, "nav.") {
		// Focus can change search bars and list geometry on other pages.
		if m.page != "profiles" && m.page != "settings" {
			body = m.contentTargets()
		}
		for _, target := range body {
			if target.ID == m.focus {
				m.revealBodyTarget(target)
				break
			}
		}
	}
	if strings.HasPrefix(m.focus, "rule.") {
		m.selectRule(m.focus)
	}
}

func (m *Model) blurPageEditors() {
	m.profilesUI.Blur()
	m.connections.Editing = false
	m.connections.Search.Blur()
	m.proxies.BlurSearch()
	m.rules.Blur()
	m.logs.Blur()
}
