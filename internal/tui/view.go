package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) resize(v tea.WindowSizeMsg) tea.Cmd {
	oldHeight := m.height
	m.overview.CancelDrag()
	m.cancelProfileDrag()
	if m.page == "settings" || m.page == "overview" || m.providersOpen || m.form == customizationForm || m.form == "profile-settings" || m.tooltip.pointer.ID != "" {
		m.hover = ""
	}
	if m.page == "proxies" {
		m.proxyFrame().PrepareResize(max(1, v.Width))
	}
	if m.logoIntro.sized && (m.width != max(1, v.Width) || m.height != max(1, v.Height)) {
		m.stopLogoIntro()
	}
	m.logoIntro.sized = true
	m.sidebar.reveal = true
	wasWide := m.customizationWide()
	m.width, m.height = max(1, v.Width), max(1, v.Height)
	m.keepWorkspacePreviewOnResize(wasWide)
	if m.focus == settingsSectionsID && !m.settingsPageHeader().owns(settingsSectionsID) {
		m.focus = "settings.language"
	}
	if m.form == "website-list" {
		m.websiteList.reveal = true
	} else if m.page == "overview" && m.form == "" {
		m.normalizeWebsiteCardFocus()
	}
	if m.page == "connections" {
		m.resizeConnectionSortFocus()
	}
	m.wizard.reveal = true
	m.ports.reveal = true
	if m.page == "connections" && m.connections.detail == nil && strings.HasPrefix(m.focus, "connection.") {
		m.revealConnection()
	}
	if m.page == "rules" && strings.HasPrefix(m.focus, "rule.") {
		m.revealRule()
	}
	m.revealContentFocus()
	if oldHeight > m.height && m.form == clientPreferenceForm && m.clientSetting.id == settingspage.AdvancedID {
		return tea.ClearScreen
	}
	return nil
}

func (m *Model) pageBody(width int) (string, []layout.Region) {
	if m.page == "overview" && m.inlineInstallVisible() {
		return m.inlineInstallBody(width)
	}
	if m.page == "connections" {
		return m.connectionsBody(width)
	}
	if m.page == "rules" {
		return m.rulesView().Full(width)
	}
	if m.page == "logs" {
		return m.logsBody(width)
	}
	if m.page == "profiles" {
		return m.profileView().Body(width)
	}
	if m.page == "proxies" {
		return m.proxyFrame().Body(width)
	}
	return "", nil
}

func (m *Model) populatePageBody(o *dashboardOptions) {
	g := dashboardGeometry(*o)
	if o.firstStartRows > 0 {
		o.firstStartLines = m.firstStartBanner(g.width, o.firstStartRows, o.Now)
	}
	if o.InlineInstall {
		card := m.inlineInstallCard(*o, g.width)
		card.paintLandscape(o, g.width)
		o.Body, o.BodyTargets = strings.Join(card.Lines, "\n"), card.Targets
		o.installClock = card.clock
		if m.inlineInstallState().step == stepVersion && !m.inlineInstallCompact(g.width) {
			// Preserve the status badge if the card's heading scrolls away.
			scroll := min(o.Scroll, max(0, len(card.Lines)-g.height))
			o.Header.coreStatusInBody = scroll <= card.statusRow && card.statusRow < scroll+g.height
		}
		return
	}
	if m.page == "connections" {
		body := m.connectionWindow(g.width, g.height)
		o.Body, o.BodyTargets = strings.Join(body.Lines, "\n"), body.Targets
		o.BodyStart, o.BodyTotal = body.Start, body.Total
		return
	}
	if m.page == "logs" && o.BodyTopRows > 0 {
		o.BodyTop = m.logs.Toolbar(g.width, o.BodyTopRows, m.logControls())
	}
	if m.page == "rules" {
		if o.BodyTopRows > 0 {
			o.BodyTop = m.ruleFrame(g.width, g.height, o.BodyTopRows).Toolbar(g.width, o.BodyTopRows)
		}
		body := m.ruleFrame(g.width, g.height, o.BodyTopRows).Window(g.width, m.scroll, g.height)
		o.Body, o.BodyTargets = strings.Join(body.Lines, "\n"), body.Targets
		o.BodyStart, o.BodyTotal = body.Start, body.Total
		return
	}
	if m.page == "profiles" {
		layout := m.profileView().Grid(g.width)
		start := max(0, min(m.scroll, layout.Total-g.height))
		body := m.profileView().Paint(layout, start, min(layout.Total, start+g.height))
		if start == 0 {
			m.firstImportScene(g, layout, &body, o.Now)
		}
		o.Body, o.BodyTargets = strings.Join(body.Lines, "\n"), body.Targets
		o.BodyStart, o.BodyTotal = start, max(layout.Total, len(body.Lines))
		return
	}
	if m.page == "proxies" {
		frame := m.proxyFrameFor(*o)
		if o.BodyTopRows > 0 {
			o.BodyTop = frame.FixedToolbar()
		}
		window := frame.Window()
		o.Body, o.BodyTargets = strings.Join(window.Lines, "\n"), window.Targets
		o.BodyPinned, o.BodyStart, o.BodyTotal = window.Pinned, window.Start, window.Total
		o.ProxyRangeLabel = window.RangeLabel
		return
	}
	o.Body, o.BodyTargets = m.pageBody(g.width)
}

func (m *Model) layout() {
	if m.page == "connections" && m.connections.frame == nil {
		defer m.beginConnectionFrame()()
	}
	var frame dashboardFrame
	m.repairPageFocus(&frame)
	m.renderFrame(&frame)
}

func (m *Model) renderLayout() {
	m.renderFrame(&dashboardFrame{})
}

func (m *Model) renderFrame(frame *dashboardFrame) {
	m.dialogBounds = layout.Region{}
	switch m.inputLayer() {
	case layerPage, layerDrawer, layerNumber:
		m.dialogPointer = ""
	}
	if m.page == "connections" && m.connections.frame == nil {
		defer m.beginConnectionFrame()()
	}
	if !m.logoVisible() {
		m.stopLogoPulse()
	}
	if !m.logoIntroVisible() {
		m.stopLogoIntro()
	}
	if dashboardGeometry(m.dashboardOptions()).sidebar {
		m.sidebarOpen = false
		if m.focus == "menu" {
			m.focus = "nav." + m.page
		}
	} else if !m.sidebarOpen && strings.HasPrefix(m.focus, "nav.") {
		// Folding navigation leaves content visible; only an explicit menu
		// action opens the compact drawer.
		m.focus = "menu"
	}
	// The inspector shares the page footer. Repair its focus before deriving
	// the active command so a resize or a closed connection takes effect now.
	if m.page == "connections" && m.connections.detail != nil && m.focus == "conn.close" &&
		(m.detailDismissOnly() || !m.canCloseDetail()) {
		m.focus = "conn.back"
	}
	o := m.navigationOptions()
	o.tooltips = &m.tooltip
	o.Sidebar = &m.sidebar
	o.settingsPointerFocus = m.settings.PointerFocus
	// Lay out the expanded controls before deriving their keyboard hints.
	p := &m.notification.panel
	var expanded string
	if p.open {
		expanded, _ = p.render(m.notification.items, m.width, m.height, dashboardOptions{Locale: m.locale, PlainButtons: m.buttonPlain(), Icons: m.icons()})
	}
	o.Scroll = m.scroll
	_, _, o.EditingInput = m.activeInputField()
	modal := o.Dim
	o.OverlayOwnsKeys = modal || p.open || m.menu.IsOpen() || m.connections.detail != nil
	g := dashboardGeometry(o)
	o.Header = m.pageHeader()
	switch m.page {
	case "connections":
		components.ResizeInput(&m.connections.search, m.connectionSearchWidth(g.width))
	case "proxies":
		components.ResizeInput(&m.proxies.Search, proxies.SearchInputWidth(g.width))
	case "rules":
		components.ResizeInput(&m.rules.Search, m.rulesView().SearchWidth(g.width))
	case "logs":
		m.logs.ResizeInput(g.width, m.logControls())
		if m.width >= 70 && m.logs.Paused() {
			state, _ := m.corePageState()
			if m.logs.NeedsPauseSummary(state, o.BodyTopRows > 0) {
				o.Header.summary = m.tr("header.paused")
			}
		}
	}
	// The overview uses foreground and background colors as pixels. Render
	// its complete layer before dimming, including the install card and chart.
	if modal && !m.lowColor() && (o.Page == "overview" || o.firstStartRows > 0) {
		o.Dim = false
	}
	m.populatePageBody(&o)
	// A short setup card can make room for diagnostics by dropping the
	// landscape. Derive shortcuts from this frame's visible controls.
	if !modal && !o.HideKeyHints {
		o.Hints = m.contextHints()
		if !o.OverlayOwnsKeys && !m.quitting && m.inlineInstallFocused() &&
			m.installLanguageAvailable() && !m.inlineInstallCompact(g.width) {
			_, o.installLanguageName = m.alternateLanguage()
		}
	}
	if m.page == "connections" && o.BodyTopRows > 0 {
		o.BodyTop = m.connectionsToolbar(g.width, o.BodyTopRows)
	}
	hoveredIcon := m.tooltip.pointer.ID
	modalTips := o.OverlayOwnsKeys
	if modalTips {
		// The active dialog owns the anchors. Paint its backdrop independently.
		o.tooltips = nil
		m.tooltip.anchors, m.tooltip.offscreen = m.tooltip.anchors[:0], layout.Region{}
	}
	base, hits, total, notifications := drawDashboardFrame(o, frame)
	m.notification.layoutWidth, m.notification.layoutHeight, m.notification.layoutPage = m.width, m.height, m.page
	if o.Dim {
		if o.CapsuleSwitches && !o.PlainSwitches {
			// Powerline capsule ends need their foreground/background contrast.
			// Preserve that contrast while dimming the underlying dashboard.
			base = theme.ShadeBackdrop(base, m.colorProfile, o.EffectiveTheme == preferences.ThemeLight)
		} else {
			base = theme.Backdrop(base)
		}
	} else if modal {
		base = theme.ShadeBackdrop(base, m.colorProfile, o.EffectiveTheme == preferences.ThemeLight)
	}
	m.total = total
	m.scroll = min(m.scroll, max(0, total-g.height))
	m.screen, m.targets = base, hits
	if !modal && !m.sidebarOpen && !m.menu.IsOpen() {
		cards := frame.overview.Cards
		if overviewSetupVisible(o) {
			cards = nil // Setup focuses its install control directly.
		}
		m.decorateContentFocus(g, notifications, cards)
		m.rememberPageView()
	}
	if strings.HasPrefix(m.focus, "notification.") && !m.notification.panel.open && !modal && !m.sidebarOpen {
		available := false
		for _, target := range hits {
			available = available || target.ID == m.focus
		}
		if !available {
			m.restoreNotificationFocus()
			m.layout()
			return
		}
	}
	if m.ports.open {
		m.screen, m.targets = m.renderPorts(base)
	} else if m.wizard.open || m.wizard.networkOpen {
		m.screen, m.targets = m.renderWizard(base)
	} else if m.form == "website-list" {
		m.screen, m.targets = m.renderWebsiteList(base)
		if m.menu.IsOpen() {
			m.reanchorMenu(m.targets)
			m.screen = m.renderMenu(m.screen, m.modalHeight())
		}
	} else if m.form == "website-editor" {
		m.screen, m.targets = m.renderWebsiteEditor(base)
	} else if m.form == clientUpdateForm {
		if m.about != nil {
			base = theme.ShadeBackdrop(m.about.View().Content, m.colorProfile, o.EffectiveTheme == preferences.ThemeLight)
		}
		m.screen, m.targets = m.renderClientUpdate(base)
	} else if m.form == terminalForm {
		m.screen, m.targets = m.renderTerminalPrompt(base)
	} else if m.form == iconPreviewForm {
		m.screen, m.targets = m.renderIconPreview(base)
	} else if m.form == lingerForm {
		m.screen, m.targets = m.renderLingerConfirmation(base)
	} else if m.form == "tun-confirm" {
		m.screen, m.targets = m.renderTUNConfirmation(base)
	} else if m.form != "" {
		m.screen, m.targets = m.renderProfileForm(base)
		if m.form == "profile-delete" && m.menu.IsOpen() {
			m.renderReplacementMenu()
		}
		if m.ownsIncrementalMenu() && m.menu.IsOpen() && len(m.targets) == 0 {
			m.dismissMenu()
		}
	} else if m.providersOpen {
		m.screen, m.targets = m.renderProviders(base)
	} else if m.page == "connections" && m.connections.detail != nil {
		m.screen, m.targets = m.renderConnectionDetail(base)
	} else if m.page == "connections" && m.connections.confirming {
		m.screen, m.targets = m.renderConnectionsCloseAll(base)
	} else if m.menu.IsOpen() {
		m.reanchorMenu(hits)
		m.screen = m.renderMenu(base, dashboardContentBottom(o))
	}
	if m.dialogLayerOpen() {
		if len(m.targets) == 0 {
			// A resize notice replaced the dialog; its scoped results end.
			m.discardScope()
		}
		// The notification layer sits above the dialog drawn this frame.
		notifications = m.renderDialogNotifications(o)
	}
	if p.open {
		// Details replace the cards and own input above the page or dialog.
		m.screen = layout.Overlay(m.screen, expanded, p.bounds.X, p.bounds.Y, m.width, m.height)
		m.targets = p.targets
	}
	m.notification.overlays = notifications
	if modalTips {
		targets := m.targets
		if m.dialogLayerOpen() {
			targets = append(slices.Clone(targets), m.notification.targets()...)
		}
		if m.menu.IsOpen() {
			targets = nil
		}
		m.tooltip.sync(targets, m.tooltipFocus(), m.hover, m.locale)
	}
	if modal && m.modalHeight() < m.height {
		// Modal layout can change focus or the available actions on this frame.
		o.Help, o.Dim, o.tooltips = m.contextHelp(), false, nil
		if !m.busy && len(m.targets) == 0 {
			o.Help = m.tr("navigation.hints.dialogBack")
			if m.form == "profile-document" {
				o.Help = m.tr("navigation.hints.quit")
			}
		}
		if modalTips {
			o.tooltips, o.Focus = &m.tooltip, m.tooltipFocus()
			o.EditingInput = o.EditingInput || m.ports.open && m.ports.editingText()
		}
		footer, _ := dashboardKeyHints(o)
		line := theme.Render(layout.Pad("  "+footer, o.Width), theme.Foreground, theme.ShellBackground, false)
		m.screen = m.screen[:strings.LastIndexByte(m.screen, '\n')+1] + line
	}
	if hoveredIcon != "" && m.hover == hoveredIcon && m.tooltip.pointer.ID == "" {
		// A layout change moved the icon out from beneath a stationary pointer.
		m.hover = ""
		m.renderLayout()
		return
	}
	if hit := tooltipAnchor(m.tooltip.anchors, m.tooltip.open); hit.ID != "" {
		area := layout.Region{X: g.x, Y: g.y, W: g.width, H: g.height}
		if m.ports.hasFieldTooltips() && hit.TooltipOnly() {
			area = m.ports.bodyBounds
		} else if modalTips || hit.Y < g.y || g.sidebar && hit.X < sidebarWidth || strings.HasPrefix(hit.ID, "notification.") {
			area = layout.Region{W: m.width, H: dashboardContentBottom(o)}
		} else if m.page == "settings" && hit.TooltipOnly() {
			// Long field descriptions should not cross into the adjacent card.
			for _, section := range frame.settings.Sections {
				if x := hit.X - g.x; x >= section.X && x < section.X+section.W {
					area.X, area.W = g.x+section.X, section.W
					break
				}
			}
		} else if pinned := len(o.BodyPinned.Lines); !hit.Tooltip.TextAnchor.Empty() && hit.Y >= g.y+pinned {
			// Node names may extend to the terminal edge, below the pinned heading.
			// The heading's own arrow keeps the full body as its placement area.
			area = layout.Region{Y: g.y + pinned, W: m.width, H: g.height - pinned}
		}
		m.screen, m.tooltip.bounds = m.renderTooltip(hit.Tooltip.Text, hit, area, notifications)
		// The next input must see the same card titles as the user, even
		// though a click or Enter dismisses the tooltip before dispatch.
		for i, target := range m.targets {
			if target.TitleRow != 0 && layout.Overlap(target.Anchor(), m.tooltip.bounds) {
				m.targets[i].PointerOnly = true
			}
		}
	}
}

func (m Model) View() tea.View {
	if m.about != nil && m.form != clientUpdateForm {
		return m.about.View()
	}
	profile := m.colorProfile
	if m.noColor {
		profile = colorprofile.ASCII
	}
	// Style the canvas cells only. View's foreground/background properties emit
	// OSC 10/11 and change the terminal's default palette, which we do not own.
	light := m.effectiveTheme() == preferences.ThemeLight
	screen, noticeY := m.ctrlCNotice(m.arrivalScreen())
	view := tea.NewView(theme.Adapt(theme.Render(screen, theme.Foreground, m.canvasBackground(), false), profile, light))
	view.Images = m.switchImages(screen, light)
	view.KeyboardEnhancements.ReportEventTypes = true
	view.ReportFocus = true // Blurring disarms a pending Ctrl+C confirmation.
	view.AltScreen = true
	view.MouseMode = tea.MouseModeAllMotion
	if !m.arrival.moving() {
		view.Cursor = m.inputCursor()
	}
	if view.Cursor != nil {
		if view.Cursor.Position.Y >= noticeY {
			view.Cursor = nil
		} else {
			view.Cursor.Color = theme.ForegroundForProfile(view.Cursor.Color, profile, light)
		}
	}
	return view
}
