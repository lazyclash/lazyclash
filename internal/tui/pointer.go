package tui

import (
	"image"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Proxy cards, settings rows and tooltips use the current frame's regions.
// Repaint when the hovered target or displayed tooltip changes.
func (m *Model) updateDashboardHover(event tea.MouseMotionMsg) (bool, tea.Cmd) {
	if m.profilesUI.Drag.Active() || m.textareaDrag != "" {
		return false, nil
	}
	if m.page != "proxies" && len(m.hoverRows) == 0 && len(m.tooltip.anchors) == 0 {
		return false, nil
	}
	if m.menu.IsOpen() {
		return false, nil
	}
	previous, previousTip, previousNotice := m.hover, m.tooltip.open, m.notification.pointerID
	m.mouse(event)
	if m.notification.Panel.Open {
		m.hover = m.notification.Panel.ActionAtPointer()
	}
	cmd := m.tooltip.motion(m.hover, image.Pt(event.X, event.Y))
	if m.hover != previous || m.tooltip.open != previousTip || m.notification.pointerID != previousNotice {
		m.renderLayout()
		// This frame can reveal delayed progress and move a timed card to overflow.
		return true, tea.Batch(cmd, m.syncNotificationTimers(time.Now()))
	}
	return true, cmd
}

func (m *Model) mouse(event tea.MouseMsg) tea.Cmd {
	layer := m.inputLayer()
	if layer == layerPage && m.page == "profiles" {
		if handled, cmd := m.profileDragMouse(event); handled {
			return cmd
		}
	}
	k := event.Mouse()
	m.notification.pointerID = 0
	for _, card := range m.notification.Overlays {
		if layout.Overlap(layout.Region{X: k.X, Y: k.Y, W: 1, H: 1}, card.Bounds) {
			m.notification.pointerID = card.ItemID
			break
		}
	}
	covered := m.tooltip.covers(k.X, k.Y)
	switch event.(type) {
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		m.tooltip.dismiss()
	}
	if _, wheel := event.(tea.MouseWheelMsg); covered && !wheel {
		m.hover = ""
		return nil
	}
	if card := m.notification.CardAt(k.X, k.Y); card != nil && dialogLayer(layer) {
		m.notificationCardMouse(event, card)
		return nil
	}
	switch layer {
	case layerNumber:
		if click, ok := event.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft {
			var tab string
			for _, target := range m.targets {
				if !target.Contains(click.X, click.Y) {
					continue
				}
				if target.ID == m.settings.Number.ID || m.notificationAction(target.ID) {
					return nil
				}
				if settings.IsTabID(target.ID) {
					tab = target.ID
				}
			}
			if cmd := m.updateCoreNumber(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil || m.settings.Number.ID != "" {
				if tab != "" && m.settings.Number.ID == "" {
					m.hover = tab
					m.settings.PointerFocus = true
					m.settingsAction(tab)
				}
				return cmd
			}
		} else {
			return nil
		}
		layer = m.inputLayer()
	case layerProviders:
		frame := m.providerFrame()
		cmd := frame.Mouse(event, m.targets)
		if _, click := event.(tea.MouseClickMsg); click && k.Button == tea.MouseLeft && frame.Hover != "" {
			m.dialogPointer = widget.PointerFocus(frame.Hover)
		}
		return m.applyProviderFrame(frame, cmd)
	case layerNotice:
		m.notificationAction(m.notification.Panel.Mouse(event))
		return nil
	case layerMenu:
		if click, ok := event.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft && m.routeMembers != nil && m.routeMembers.choices != nil {
			return m.applyRouteMember(m.memberClick(click))
		}
		return m.applyMenuResult(m.menu.Mouse(event))
	case layerNetwork:
		if handled, cmd := m.textareaMouse(event); handled {
			return cmd
		}
		return m.networkMouse(event)
	case layerMirrorGuide:
		if _, wheel := event.(tea.MouseWheelMsg); wheel {
			return nil
		}
	case layerConnection:
		return m.connectionDialogMouse(event)
	case layerForm:
		switch m.form {
		case clientUpdateForm:
			return m.clientUpdateMouse(event)
		case customizationForm, "profile-document":
			if handled, cmd := m.textareaMouse(event); handled {
				return cmd
			}
		}
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel && m.notification.Covers(k.X, k.Y) {
		return nil
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && layer == layerForm {
		return m.formWheel(wheel)
	}
	if wheel, ok := event.(tea.MouseWheelMsg); ok && m.sidebarWheel(wheel) {
		return nil
	}
	if layer == layerDrawer {
		if _, clicked := event.(tea.MouseClickMsg); clicked && k.Button == tea.MouseLeft && k.X >= min(frame.SidebarWidth, m.width) {
			m.sidebarOpen, m.focus = false, "menu"
			return nil
		}
	}
	if _, clicked := event.(tea.MouseClickMsg); clicked && k.Button == tea.MouseRight &&
		(layer == layerPage || layer == layerForm && m.form == "website-list") {
		if m.page == "overview" {
			m.openWebsiteMenuAt(k.X, k.Y)
			return nil
		}
		m.openProfileMenuAt(k.X, k.Y)
		return nil
	}
	if _, wheel := event.(tea.MouseWheelMsg); wheel {
		if m.page == "settings" || m.page == "profiles" || m.page == "overview" {
			m.hover = ""
		}
		if k.Button != tea.MouseWheelUp && k.Button != tea.MouseWheelDown {
			return nil
		}
		d := 3
		if k.Button == tea.MouseWheelUp {
			d = -3
		}
		if layer == layerWizard {
			m.wizard.Scroll = max(0, m.wizard.Scroll+d)
		} else if m.page == "logs" {
			m.applyLogs(m.logs.Scroll(d, m.logViewport()))
		} else if m.page == "proxies" && layer == layerPage {
			m.scrollProxies(k, d)
		} else {
			m.scroll = max(0, m.scroll+d)
		}
		return nil
	}
	m.hover = ""
	_, pressed := event.(tea.MouseClickMsg)
	for _, r := range m.targets {
		if r.Contains(k.X, k.Y) {
			if k.X >= r.X+int(r.HoverInset) {
				m.hover = r.ID
				if r.Tooltip.HoverID != "" && image.Pt(k.X, k.Y).In(r.TooltipTextRect()) {
					m.hover = r.Tooltip.HoverID
				}
			}
			if r.TooltipOnly() {
				return nil
			}
			if pressed && k.Button == tea.MouseLeft {
				switch layer {
				case layerMirrorGuide:
					return m.activateMirrorGuide(r.ID)
				case layerWizard, layerForm:
					if handled, cmd := m.clearInputField(r.ID); handled {
						return cmd
					}
					if layer == layerWizard {
						return m.wizardClick(r.ID, image.Pt(k.X, k.Y), time.Now())
					}
					m.dialogPointer = widget.PointerFocus(r.ID)
					return m.formClick(r.ID)
				case layerPage, layerDrawer:
					return m.pageClick(r, k.Y)
				}
			}
			break
		}
	}
	// Row backgrounds are a visual fallback after control and tooltip hits.
	if m.hover == "" && layer == layerPage && len(m.hoverRows) > 0 && !m.notification.Covers(k.X, k.Y) {
		m.hover = layout.RowHoverAt(m.hoverRows, k.X, k.Y)
	}
	return nil
}

type preflightClick struct {
	point image.Point
	at    time.Time
}

func (m *Model) wizardClick(id string, point image.Point, now time.Time) tea.Cmd {
	w := &m.wizard
	replace := w.Replacing && !m.downloads.Open && !m.busy
	// A fast preflight can put Confirm under the second press of a double-click.
	// Leave Back focused so Enter still exits the review.
	if last := m.preflightClick; replace && w.Step == core.Confirm && id == "install" &&
		last.point == point && now.Sub(last.at) < 500*time.Millisecond {
		return nil
	}
	// Retry checks the selected source again, so the candidate may have changed.
	check := replace && (w.Step == core.Source && id == "install" || w.Step == core.Result && id == "retry")
	m.dialogPointer = widget.PointerFocus(id)
	w.Focus = id
	cmd := m.wizardActivate(id)
	if check && m.busy {
		m.preflightClick = preflightClick{point: point, at: now}
	}
	return cmd
}

func (m *Model) formWheel(wheel tea.MouseWheelMsg) tea.Cmd {
	switch m.form {
	case customizationForm:
		m.customizationWheel(wheel)
	case "profile-document":
		if e := m.profileDialogs.editor.inline; e != nil && e.preview != nil && !e.discardPrompt() && !m.busy && !m.quitting {
			point := layout.Region{X: wheel.X, Y: wheel.Y, W: 1, H: 1}
			for _, hit := range m.targets {
				if hit.ID == profileEditorPreview && layout.Overlap(hit, point) {
					return e.preview.Scroll(wheel)
				}
			}
		}
	case "runtime-config":
		return m.profileDialogs.runtimeConfig.Scroll(wheel)
	case "website-list":
		m.websiteListWheel(wheel)
	default:
		if m.profileFieldsForm() {
			m.hover = ""
			switch wheel.Button {
			case tea.MouseWheelUp:
				m.profileDialogs.fields.scrollBy(-1)
			case tea.MouseWheelDown:
				m.profileDialogs.fields.scrollBy(1)
			}
		}
	}
	return nil
}

func (m *Model) formClick(id string) tea.Cmd {
	switch m.form {
	case geoForm:
		return m.geoAction(id)
	case "runtime-config":
		return m.runtimeConfigClick(id)
	case "website-list":
		return m.websiteListAction(id)
	case "website-editor":
		return m.websiteEditorAction(id)
	case terminalForm:
		return m.terminalPromptAction(id)
	case iconPreviewForm:
		return m.iconPreviewAction(id)
	case lingerForm:
		return m.lingerConfirmationAction(id)
	case "tun-confirm":
		return m.tunConfirmationAction(id)
	case "profile-document":
		return m.profileEditorActivate(id)
	case customizationForm:
		cmd := m.customizationClick(id)
		// Rows and their actions can hand focus to the owning list or rail.
		focus := m.profileDialogs.customization.Page.Focus
		if focus == overrides.ListID || focus == overrides.MemberRowsID || strings.HasPrefix(focus, overrides.RailPrefix) {
			m.dialogPointer = widget.PointerFocus(focus)
		}
		return cmd
	case "profile-delete":
		return m.profileDeleteMouse(id)
	}
	if m.profileFieldsForm() {
		return m.profileCreateMouse(id)
	}
	return m.textFormAction(id)
}

func (m *Model) pageClick(hit layout.Region, pointerY int) tea.Cmd {
	id := hit.ID
	if isScrollControlID(id) {
		if strings.HasPrefix(id, "content.") {
			m.contentScrollClick(id, pointerY)
		} else {
			m.sidebarScrollClick(id, pointerY)
		}
		return nil
	}
	if page, ok := strings.CutPrefix(id, "nav."); ok {
		m.settings.PointerFocus = page == "settings"
		m.navigate(page)
		m.pagePointer = widget.PointerFocus(m.focus)
		return nil
	}
	if id == "logo" {
		return m.openAbout()
	}
	if m.sidebarOpen && id != "menu" {
		return nil
	}
	if m.notificationAction(id) {
		return nil
	}
	if id == frame.InstallLanguageID {
		return m.switchInstallLanguage()
	}
	if strings.HasPrefix(id, "setup.") {
		m.focus = id
		m.pagePointer = widget.PointerFocus(id)
		return m.inlineInstallActivate(id)
	}
	if !m.pageActionAvailable(id) || hit.PointerOnly && m.revealCardFragment(id) {
		return nil
	}
	if id == settingsSectionsID {
		// Keep the body focus for the menu's selection and Escape destination.
		m.openSettingsSections()
		return nil
	}
	if id == settings.GeoID && m.busy {
		return m.activate(id)
	}
	if m.page == "proxies" && (id == "proxies.search" || id == "proxies.search-hint") {
		return m.focusProxySearch()
	}
	m.focus = id
	m.pagePointer = widget.PointerFocus(id)
	m.settings.PointerFocus = m.page == "settings"
	if m.settings.PointerFocus || layout.RowHoverAt(m.hoverRows, hit.X, pointerY) != "" {
		m.hover = ""
	}
	if handled, cmd := m.profileCardClick(id); handled {
		return cmd
	}
	if m.page == "rules" && strings.HasPrefix(id, "rule.") {
		m.selectRule(id)
		return nil
	}
	return m.activate(id)
}

func (m *Model) dragHit(x, y int) layout.Region {
	point := layout.Region{X: x, Y: y, W: 1, H: 1}
	if m.notification.Covers(x, y) || layout.Overlap(point, m.tooltip.bounds) {
		return layout.Region{}
	}
	for _, target := range m.targets {
		if layout.Overlap(point, target) {
			return target
		}
	}
	return layout.Region{}
}
