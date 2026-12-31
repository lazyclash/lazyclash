package tui

import (
	"slices"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) resize(v tea.WindowSizeMsg) tea.Cmd {
	m.rememberProxyLayout(v)
	if m.proxyScroll != nil && (m.width != v.Width || m.height != v.Height) {
		// The old row numbers no longer describe this geometry. Wait
		// for the resized view before accepting a remote node click.
		m.clearProxyScroll()
		m.proxyScroll = &proxyScrollViews{}
	}
	oldHeight := m.height
	m.overview.CancelDrag()
	m.cancelProfileDrag()
	if m.page == "settings" || m.page == "overview" || m.providersOpen || m.form == customizationForm || m.form == "profile-settings" || m.tooltip.pointer.ID != "" {
		m.hover = ""
	}
	if m.page == "proxies" {
		m.proxyFrame().PrepareResize(max(1, v.Width))
	}
	m.arrival.sized = true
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
	m.wizard.Reveal = true
	m.network.Reveal = true
	if m.page == "connections" && m.connections.Detail == nil && strings.HasPrefix(m.focus, "connection.") {
		m.revealConnection()
	}
	if m.page == "rules" && strings.HasPrefix(m.focus, "rule.") {
		m.revealRule()
	}
	m.revealContentFocus()
	if oldHeight > m.height && m.form == clientPreferenceForm && m.clientSetting.id == settings.AdvancedID {
		return tea.ClearScreen
	}
	return nil
}

func (m *Model) populatePageBody(o *dashboardOptions) frame.Geometry {
	g := dashboardGeometry(*o)
	if o.InlineInstall {
		card := m.inlineInstallCard(*o, g.Width)
		o.Body.Block = card.Block
		o.installCard = &card
		if m.inlineInstallState().Step == core.Source && !core.CompactSetup(g.Width, m.width, g.Height) {
			// Preserve the status badge if the card's heading scrolls away.
			scroll, _ := o.Body.Viewport(o.Scroll, g.Height)
			o.Header.coreStatusInBody = scroll <= card.StatusRow && card.StatusRow < scroll+g.Height
		}
		return g
	}
	switch m.page {
	case "connections":
		view := m.connectionView()
		widget.ResizeInput(&m.connections.Search, view.SearchWidth(g.Width))
		o.Body = m.connectionWindow(g.Width, g.Height)
		if o.BodyTopRows > 0 {
			o.Body.Top = m.connectionView().Toolbar(g.Width, o.BodyTopRows)
		}
	case "logs":
		controls := m.logControls()
		m.logs.ResizeInput(g.Width, controls)
		if m.width >= 70 && m.logs.Reading().Paused {
			state, _ := m.corePageState()
			if m.logs.NeedsPauseSummary(state, o.BodyTopRows > 0) {
				o.Header.summary = m.tr("header.paused")
			}
		}
		if o.BodyTopRows > 0 {
			o.Body.Top = m.logs.Toolbar(g.Width, o.BodyTopRows, controls)
		}
		o.Body.Block = m.logs.View(m.logContext(g.Width))
	case "rules":
		rules := m.ruleFrame(g.Width, g.Height, o.BodyTopRows)
		widget.ResizeInput(&m.rules.Search, rules.SearchWidth(g.Width))
		o.Body = rules.Window(g.Width, m.scroll, g.Height)
		if o.BodyTopRows > 0 {
			o.Body.Top = rules.Toolbar(g.Width, o.BodyTopRows)
		}
	case "profiles":
		profiles := m.profileView()
		grid := profiles.Grid(g.Width)
		start := max(0, min(m.scroll, grid.Total-g.Height))
		o.Body.Block = profiles.Paint(grid, start, min(grid.Total, start+g.Height))
		o.Body.Start, o.Body.Total = start, grid.Total
	case "proxies":
		widget.ResizeInput(&m.proxies.Search, proxies.SearchInputWidth(g.Width))
		proxies := m.proxyFrameFor(*o)
		o.Body = proxies.Window()
		if o.BodyTopRows > 0 {
			o.Body.Top = proxies.FixedToolbar()
		}
	}
	return g
}

func (m *Model) layout()       { m.renderFrame(true) }
func (m *Model) renderLayout() { m.renderFrame(false) }

func (m *Model) renderFrame(repairFocus bool) {
	m.openingPaint.painted()
	if m.page == "connections" && m.connections.Frame == nil {
		m.connections.Frame = &connections.Frame{}
		defer func() { m.connections.Frame = nil }()
	}
	// Focus repair can cache a complete overview for this draw.
	// Text and graphics share one set of layout marks. Only image-capable
	// terminals receive the image decorations used by the other controls.
	m.marks, m.decorations = nil, nil
	images := m.capabilities.CanRenderImages()
	if !m.lowColor() && (m.capabilities.CapsuleGlyphs() || images) {
		m.marks = &widget.Decorations{SquareSwitches: m.pixelSwitches, ReducedMotion: m.capabilities.ReducedMotion()}
	}
	if m.marks != nil && images {
		m.decorations = m.marks
		if m.icons() == widget.GraphicIcons {
			if m.busy {
				m.decorations.BusyFrame = m.spinner.View()
			}
			m.iconSet = m.iconSet.ForCell(m.capabilities.CellSize())
			m.decorations.Icons = m.iconSet
		}
	}
	cache := &dashboardFrame{}
	if repairFocus {
		m.repairPageFocus(cache)
	}
	m.prepareFrame()
	o := m.navigationOptions()
	o.tooltips = &m.tooltip
	m.sidebar.rates = [2]string{}
	o.Sidebar = &m.sidebar
	o.settingsPointerFocus = m.settings.PointerFocus
	// Lay out the expanded controls before deriving their keyboard hints.
	p := &m.notification.Panel
	var expanded string
	if p.Open {
		expanded, _ = p.Render(m.notification.Items, m.width, m.height, notice.View{Decorations: m.decorations, Locale: m.locale, PlainButtons: m.lowColor(), Icons: m.icons()})
	}
	o.Scroll = m.scroll
	_, _, o.EditingInput = m.activeInputField()
	modal := o.Dim
	o.OverlayOwnsKeys = modal || p.Open || m.menu.IsOpen() || m.connections.Detail != nil
	o.Header = m.pageHeader()
	// Switches and charts need both cell colors. Shade the complete page
	// once so nested labels and gaps keep the same background as their card.
	shade := modal && !m.lowColor() && (m.decorations != nil || o.Page == "overview" || o.Page == "settings")
	o.Dim = modal && !shade
	if modal && o.Page == "settings" {
		// Hide row highlights without changing the focus restored on dismissal.
		o.Focus, o.Hover = "", ""
	}
	g := m.populatePageBody(&o)
	if !modal && !o.HideKeyHints && !o.suppressFooter {
		o.Hints = m.contextHints()
		if !o.OverlayOwnsKeys && !m.quitting && m.inlineInstallFocused() &&
			m.installLanguageAvailable() && !core.CompactSetup(g.Width, m.width, g.Height) {
			_, o.installLanguageName = m.alternateLanguage()
		}
	}
	hoveredIcon := m.tooltip.pointer.ID
	if o.OverlayOwnsKeys {
		// The active dialog owns the anchors. Paint its backdrop independently.
		o.tooltips = nil
		m.tooltip.anchors, m.tooltip.offscreen = m.tooltip.anchors[:0], layout.Region{}
	}
	base, hits, total, notifications := drawDashboardFrame(o, cache)
	m.notification.layoutWidth, m.notification.layoutHeight, m.notification.layoutPage = m.width, m.height, m.page
	var behind pageBackdrop
	if m.dialogLayerOpen() {
		// Capture the page before the dialog replaces cells. The dialog and
		// its notifications resolve their own marks after all overlays.
		if m.about != nil && m.form == clientUpdateForm {
			// Use the same frozen frame as the standalone page, including
			// its footer. The dashboard underneath is fully obscured.
			art := m.about.View()
			base, behind.images = art.Content, art.Images
		} else {
			base, behind.controls = m.marks.Resolve(base)
		}
		behind.screen, behind.targets, behind.shade = base, hits, shade
		if m.decorations != nil && m.contentLayer() == layerMirrorGuide && m.downloads.Open {
			// Compose the editor and page before applying one common veil.
			base, _ = m.renderWizard(base)
			parent := &dialogBackdrop{bounds: m.dialogBounds}
			base, parent.controls = m.marks.Resolve(base)
			parent.screen, behind.parent = base, parent
			m.dialogBounds = layout.Region{}
		}
	}
	if shade {
		base = theme.ShadeBackdrop(base, m.colorProfile, o.EffectiveTheme == prefs.ThemeLight)
	} else if modal {
		base = theme.Backdrop(base)
	}
	m.total = total
	m.scroll = min(m.scroll, max(0, total-g.Height))
	m.screen, m.targets = base, hits
	m.hoverRows = m.hoverRows[:0]
	if !o.OverlayOwnsKeys && !m.sidebarOpen {
		for _, row := range cache.hoverRows() {
			if visible, ok := o.Body.Project(g, m.scroll, row); ok {
				m.hoverRows = append(m.hoverRows, visible)
			}
		}
	}
	if !modal && !m.sidebarOpen && !m.menu.IsOpen() {
		cards := cache.overview.Cards
		if overviewSetupVisible(o) {
			cards = nil // Setup focuses its install control directly.
		}
		m.decorateContentFocus(g, notifications, cards)
		m.rememberPageView()
	}
	if strings.HasPrefix(m.focus, "notification.") && !m.notification.Panel.Open && !modal && !m.sidebarOpen {
		if _, ok := layout.Find(hits, m.focus); !ok {
			m.restoreNotificationFocus()
			m.layout()
			return
		}
	}
	m.renderOverlay(base, &o)
	if parent := behind.parent; parent != nil {
		parent.front = m.dialogBounds
		m.coverDialog(parent.bounds) // Notifications avoid both dialogs.
	}
	if m.dialogLayerOpen() {
		if len(m.targets) == 0 {
			// A resize notice replaced the dialog; its scoped results end.
			m.discardScope()
		}
		// The notification layer sits above the dialog drawn this frame.
		notifications = m.renderDialogNotifications(o)
	}
	if p.Open {
		// Details replace the cards and own input above the page or dialog.
		m.screen = layout.Overlay(m.screen, expanded, p.Bounds.X, p.Bounds.Y, m.width, m.height)
		m.targets = p.Targets
	}
	m.notification.Overlays = notifications
	if o.OverlayOwnsKeys {
		targets := m.targets
		if m.dialogLayerOpen() {
			targets = append(slices.Clone(targets), m.notification.Targets()...)
		}
		if m.menu.IsOpen() {
			targets = nil
		}
		m.tooltip.sync(targets, m.tooltipFocus(), m.hover, m.locale)
	}
	if modal && m.modalHeight() < m.height {
		// Modal layout can change focus or the available actions on this frame.
		o.Help, o.Dim = m.contextHelp(), false
		if !m.busy && len(m.targets) == 0 {
			o.Help = m.tr("navigation.hints.dialogBack")
			if m.form == "profile-document" {
				o.Help = m.tr("navigation.hints.quit")
			}
		}
		o.tooltips, o.Focus = &m.tooltip, m.tooltipFocus()
		o.EditingInput = o.EditingInput || m.network.Open && m.network.EditingText()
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
	underTooltip := m.screen
	m.paintTooltip(&o, g, cache)
	m.screen, m.painted = m.marks.Resolve(m.screen)
	m.marks, m.decorations = nil, nil
	cards := cache.overview.Cards
	var chart layout.Region
	switch {
	case m.page == "settings":
		cards = cache.settings.Sections
	case o.installCard != nil:
		cards = o.installCard.Panels()
		chart = o.installCard.Chart
	case overviewSetupVisible(o):
		cards = nil
	}
	m.chartImage = m.placeChart(cache.overview.Plot, chart, g)
	m.surfaces = m.surfaceImages(g, cards, base, underTooltip, behind)
	m.pictures.Assign(m.surfaces)
	key := m.canvasKey(m.screen)
	if m.canvas == nil || m.canvas.key != key {
		m.canvas = &preparedCanvas{key: key, content: sync.OnceValue(key.render)}
	}
}

func (m *Model) prepareFrame() {
	m.dialogBounds = layout.Region{}
	switch m.inputLayer() {
	case layerPage, layerDrawer:
		m.dialogPointer = ""
	}
	if m.sidebarVisible() {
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
	focus := m.dialogFocus()
	if m.page == "connections" && m.connections.Detail != nil && *focus == "conn.close" &&
		(connections.DismissOnly(m.width, m.height) || !m.canCloseDetail()) {
		*focus = "conn.back"
	}
}

func (m *Model) renderOverlay(base string, o *dashboardOptions) {
	switch m.contentLayer() {
	case layerNetwork:
		m.screen, m.targets = m.renderNetwork(base)
		if m.menu.IsOpen() {
			m.reanchorMenu(m.targets)
			m.screen = m.renderMenu(m.screen, m.modalHeight())
		}
	case layerWizard:
		m.screen, m.targets = m.renderWizard(base)
	case layerMirrorGuide:
		if m.downloads.Open && m.decorations == nil {
			base, _ = m.renderWizard(base)
			base, _ = m.marks.Resolve(base)
			base = theme.ShadeBackdrop(base, m.colorProfile, o.EffectiveTheme == prefs.ThemeLight)
		}
		m.screen, m.targets = m.renderMirrorGuide(base)
	case layerProviders:
		m.screen, m.targets = m.renderProviders(base)
	case layerConnection:
		if m.connections.Detail != nil {
			m.screen, m.targets = m.connectionInspector(m.detailActive()).Render(base, m.width, m.height)
			m.coverDialog(m.connections.DetailBounds)
		} else {
			m.screen, m.targets = m.renderConnectionsCloseAll(base)
		}
	case layerForm:
		switch m.form {
		case geoForm:
			m.screen, m.targets = m.renderGeoManager(base)
		case "website-list":
			m.screen, m.targets = m.renderWebsiteList(base)
			if m.menu.IsOpen() {
				m.reanchorMenu(m.targets)
				m.screen = m.renderMenu(m.screen, m.modalHeight())
			}
		case "website-editor":
			m.screen, m.targets = m.renderWebsiteEditor(base)
		case clientUpdateForm:
			m.screen, m.targets = m.renderClientUpdate(base)
		case terminalForm:
			m.screen, m.targets = m.renderTerminalPrompt(base)
		case iconPreviewForm:
			m.screen, m.targets = m.renderIconPreview(base)
		case overrideRestartForm:
			m.screen, m.targets = m.renderOverrideRestart(base)
		case lingerForm:
			m.screen, m.targets = m.renderLingerConfirmation(base)
		case "tun-confirm":
			m.screen, m.targets = m.renderTUNConfirmation(base)
		default:
			m.screen, m.targets = m.renderProfileForm(base)
			if m.form == "profile-delete" && m.menu.IsOpen() {
				m.renderReplacementMenu()
			}
			if m.ownsIncrementalMenu() && m.menu.IsOpen() && len(m.targets) == 0 {
				m.dismissMenu()
			}
		}
	default:
		if m.menu.IsOpen() {
			m.reanchorMenu(m.targets)
			m.screen = m.renderMenu(base, dashboardContentBottom(*o))
		}
	}
}

// Bubble Tea requests a view even for background events and pointer motion
// that leave the screen alone. Only the cell text is shared by model copies.
// Cursor, images and transient notices are still resolved on each call.
type preparedCanvas struct {
	key     canvasKey
	content func() string
}

type canvasKey struct {
	screen, background string
	profile            colorprofile.Profile
	light              bool
}

func (m *Model) canvasKey(screen string) canvasKey {
	profile := m.colorProfile
	if m.noColor {
		profile = colorprofile.ASCII
	}
	return canvasKey{screen, m.canvasBackground(), profile, m.effectiveTheme() == prefs.ThemeLight}
}

func (k canvasKey) render() string {
	return terminal.PrepareCenteredText(theme.Adapt(theme.Canvas(k.screen, k.background), k.profile, k.light))
}

func (m Model) View() tea.View {
	if m.outputPace.TrackScroll() && m.capabilities.Remote() {
		m.outputPace.OpeningGrid((m.page == "overview" || m.page == "proxies") && !m.quitting)
	}
	if m.setupLanguageFrame != nil {
		return *m.setupLanguageFrame
	}
	if m.about != nil && m.form != clientUpdateForm {
		return m.about.View()
	}
	// Style the canvas cells only. View's foreground/background properties emit
	// OSC 10/11 and change the terminal's default palette, which we do not own.
	base := m.arrivalScreen()
	screen, noticeY := m.ctrlCNotice(base)
	key := m.canvasKey(screen)
	var content string
	if m.canvas != nil && m.canvas.key == key {
		content = m.canvas.content()
	} else {
		content = key.render()
	}
	view := tea.NewView(content)
	if m.proxyScroll != nil && !m.quitting {
		m.outputPace.TagScroll(&view, m.proxyScroll.last)
	}
	if base == m.screen {
		view.Images = m.appendGraphics(view.Images, key.light, noticeY)
	}
	view.KeyboardEnhancements = terminal.KeyboardEnhancements()
	view.ReportFocus = true // Blurring disarms a pending Ctrl+C confirmation.
	view.AltScreen = true
	view.MouseMode = tea.MouseModeAllMotion
	view.Cursor = m.inputCursor()
	if view.Cursor != nil {
		if view.Cursor.Position.Y >= noticeY {
			view.Cursor = nil
		} else {
			view.Cursor.Color = theme.ForegroundForProfile(view.Cursor.Color, key.profile, key.light)
		}
	}
	return view
}
