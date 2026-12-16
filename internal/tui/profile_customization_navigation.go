package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type customizationItem struct {
	action string
	label  string
	note   string
}

func (m *Model) customizationItem(action string) customizationItem {
	return customizationItem{action: action, label: m.tr("customization." + action)}
}

func (m *Model) customizationItems(actions ...string) []customizationItem {
	items := make([]customizationItem, 0, len(actions))
	for _, action := range actions {
		items = append(items, m.customizationItem(action))
	}
	return items
}

func (m *Model) customizationRows() []customizationItem {
	c := &m.profileDialogs.customization
	items := m.customizationItems
	switch c.Page.Name {
	case "hub":
		return m.customizationRail()
	case "profile":
		return nil
	case "rules":
		rows := make([]customizationItem, 0, len(c.Rules()))
		for i, rule := range c.Rules() {
			rows = append(rows, customizationItem{"rule-row", fmt.Sprintf("%d  %s", i+1, layout.Clean(rule.Text)), m.customizationSource(rule.Source)})
		}
		return rows
	case "proxies", "groups":
		rows := make([]customizationItem, 0, len(c.Outbounds()))
		for _, row := range c.Outbounds() {
			kind, _ := row.Fields["type"].(string)
			rows = append(rows, customizationItem{"outbound-row", layout.Clean(row.Name), strings.TrimSpace(layout.Clean(kind) + " · " + m.customizationSource(row.Source))})
		}
		return rows
	case "rule-placement":
		return items("prepend", "append")
	}
	return nil
}

func (m *Model) customizationSource(source mihomo.EditSource) string {
	key := "base"
	switch source {
	case mihomo.EditSourceOverlay:
		key = "profile"
	case mihomo.EditSourceGlobalOverlay:
		key = "global"
	case mihomo.EditSourceCustom:
		key = "custom"
	}
	return m.tr("customization.origin." + key)
}

func (m *Model) customizationOverrideStatus(present, enabled bool) string {
	if !present {
		return m.tr("customization.absent")
	}
	if enabled {
		return m.tr("customization.enabled")
	}
	return m.tr("customization.disabled")
}

func (m *Model) activateCustomizationRow(index int) tea.Cmd {
	c := &m.profileDialogs.customization
	rows := m.customizationRows()
	if index < 0 || index >= len(rows) {
		return nil
	}
	if c.IncrementalPage() {
		c.Page.Selected = index
		return m.focusIncremental(customList)
	}
	if c.Page.Name == "hub" {
		if index == workspaceGlobalItem {
			return m.openWorkspaceGlobalOverride(customizationAction(index))
		}
		m.selectWorkspaceDetail(index, false)
		return nil
	}
	c.Page.Selected, c.Page.Focus = index, customList
	m.failure = ""
	action := rows[index].action
	switch action {
	case "prepend", "append":
		return m.openCustomizationInput(action, "", m.tr("customization.rule_placeholder"))
	}
	return nil
}

// Move between peers by keeping exactly one workspace-list parent on the stack.
func (m *Model) selectWorkspaceDetail(index int, followRail bool) {
	c := &m.profileDialogs.customization
	rows := m.customizationRail()
	if index < 0 || index >= len(rows) || index == workspaceGlobalItem || c.Page.Name != "hub" && c.Depth() != 1 {
		return
	}
	if c.SelectDetail(index, rows[index].action, customizationAction(index), customBack) {
		m.failure = ""
	}
	if m.customizationWide() && (followRail || c.IncrementalPreview()) {
		c.Page.Focus = customizationRailAction(false, index)
	}
}

func (m *Model) openWorkspaceGlobalOverride(trigger string) tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.WorkspacePage() || !m.targetVisible(trigger) {
		return nil
	}
	if c.Dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	c.Page.Focus = trigger
	c.syncRailFocus()
	return m.openGlobalOverride()
}

func (m *Model) customizationConfirm() tea.Cmd {
	c := &m.profileDialogs.customization
	switch c.Confirmation {
	case "discard":
		if c.ParentIsEditor() {
			c.Back()
			m.closeIncrementalEditor()
		} else {
			m.closeCustomization()
		}
	case "delete":
		return m.changeGlobalCustomizationOverride(true)
	}
	return nil
}

func (m *Model) customizationClick(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy || m.quitting {
		return nil
	}
	if item := m.workspaceSaveNotice(); item != nil && id == workspaceSaveCloseID(item.ID) && m.targetVisible(id) {
		m.notificationAction(id)
		return nil
	}
	if handled, cmd := m.incrementalClick(id); handled {
		return cmd
	}
	if raw, ok := strings.CutPrefix(id, customizationRailPrefix); ok {
		if index, err := strconv.Atoi(raw); err == nil && m.workspacePreviewInRail() && c.Depth() == 1 && m.targetVisible(id) {
			if index == workspaceGlobalItem {
				return m.openWorkspaceGlobalOverride(id)
			}
			m.selectWorkspaceDetail(index, false)
		}
		return nil
	}
	if row, ok := strings.CutPrefix(id, "customization.row."); ok {
		i, err := strconv.Atoi(row)
		if err == nil && (c.Page.Name != "hub" || m.targetVisible(id)) {
			return m.activateCustomizationRow(i)
		}
		return nil
	}
	if tab, ok := strings.CutPrefix(id, customizationPreviewPrefix); ok && c.AggregatePreview(m.customizationWide()) && m.targetVisible(id) && slices.Contains(customizationPreviewTabs[:], tab) {
		c.PreviewTab, c.Page.Focus = tab, id
		return nil
	}
	switch id {
	case customizationDiffLocal, customizationDiffAll:
		if m.workspaceDiffShown() && m.targetVisible(id) {
			c.fullDiff = id == customizationDiffAll
			c.Page.Focus = id
		}
	case customizationRailPreview:
		if c.Page.Name == "hub" && m.targetVisible(id) {
			c.Page.Focus = id
			if !m.customizationWide() {
				c.Open("preview", c.PreviewFocus)
				if c.Page.Focus == "" {
					c.Page.Focus = customizationPreviewPrefix + c.PreviewTab
				}
			}
		}
	case customIncrementalEdit:
		if kind := c.PreviewKind(); kind != "" && m.targetVisible(id) {
			m.failure, m.message = "", ""
			c.Page.Focus = id
			c.Open(kind, customList)
			return m.beginIncrementalEditor()
		}
	case customDocument:
		c.Page.Focus = customDocument
	case customOpenDocument:
		if cmd := m.openWorkspaceDocument(); cmd != nil {
			c.Page.Focus = customOpenDocument
			return cmd
		}
	case customOverrideToggle:
		if c.Page.Name != globalOverridePage {
			return nil
		}
		c.Page.Focus = customOverrideToggle
		return m.changeGlobalCustomizationOverride(false)
	case customOverrideDelete:
		if c.Page.Name != globalOverridePage || c.global == nil || len(c.global.Bytes) == 0 {
			return nil
		}
		if c.Dirty {
			m.failure = m.tr("customization.finish_draft")
			return nil
		}
		c.Page.Focus = customOverrideDelete
		c.Confirmation = "delete"
		c.Open("confirm", customBack)
	case customOverrideEdit:
		return m.editCustomizationOverride()
	case customText:
		c.Page.Focus = customText
		return c.text.Focus()
	case incrementalReferences:
		m.openIncrementalReferences()
	case customBack:
		return m.customizationBack()
	case customClose:
		if c.WorkspacePage() && m.targetVisible(id) {
			m.requestCustomizationClose()
		}
	case customSave:
		switch c.Page.Name {
		case "confirm":
			return m.customizationConfirm()
		case "input":
			return m.submitCustomizationText()
		}
		return m.saveCustomization()
	case customAdd:
		switch c.Page.Name {
		case "rules":
			c.Open("rule-placement", customList)
		case "proxies", "groups":
			key := "proxy_placeholder"
			if c.Page.Name == "groups" {
				key = "group_placeholder"
			}
			return m.openCustomizationInput("add-outbound", "", m.tr("customization."+key))
		}
	}
	return nil
}

func (m *Model) customizationKey(key tea.KeyPressMsg) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() && !m.busy && !m.quitting {
		if handled, cmd := m.incrementalKey(key); handled {
			return cmd
		}
	}
	if key.String() == "esc" {
		if item := m.workspaceSaveNotice(); item != nil && c.Page.Focus == workspaceSaveCloseID(item.ID) {
			m.dismissNotificationID(item.ID)
			return nil
		}
		return m.customizationBack()
	}
	if m.busy || m.quitting {
		return nil
	}
	if key.String() == "ctrl+s" && c.Page.Name == "input" {
		return m.submitCustomizationText()
	}
	if c.Page.Focus == customText && key.String() != "tab" && key.String() != "shift+tab" {
		return m.customizationTextInput(key)
	}
	rows := m.customizationRows()
	// A short workspace can still paint its return and edit actions
	// when there is no room for a document or all its controls.
	workspace := c.WorkspacePage()
	if c.Page.Focus == customDocument {
		switch key.String() {
		case "up", "down", "left", "right", "h", "j", "k", "l", "pgup", "pgdown", "home", "end":
			if !workspace || m.targetVisible(customDocument) {
				return c.inline.scroll(key)
			}
			return nil
		}
	}
	if m.workspaceDiffShown() && workspaceDiffScopeID(c.Page.Focus) &&
		(key.String() == "left" || key.String() == "right") {
		step := 1
		if key.String() == "left" {
			step = -1
		}
		if id := m.workspaceDiffScopeControl(false).NextFocus(step); m.targetVisible(id) {
			c.Page.Focus = id
		}
		return nil
	}
	if (c.Page.Name == "hub" || m.workspacePreviewInRail()) && m.customizationHomeDirection(key.String()) {
		return nil
	}
	switch key.String() {
	case "tab", "shift+tab":
		focus := m.customizationFocusOrder(len(rows) != 0)
		if workspace {
			rail := m.workspaceRailIDs()
			focus = slices.DeleteFunc(focus, func(id string) bool { return !m.targetVisible(id) && !slices.Contains(rail, id) })
			if len(focus) == 0 {
				return nil
			}
		}
		c.Page.Focus = components.NextFocus(focus, c.Page.Focus, key.String() == "shift+tab")
		if c.Page.Name == "hub" {
			c.syncRailFocus()
		}
		if c.Page.Focus == customText {
			return c.text.Focus()
		}
		if c.Page.Name == "input" {
			c.text.Blur()
		}
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		if c.Page.Name != "hub" {
			m.moveCustomizationRow(key.String(), len(rows))
		}
	case "enter", "space":
		// Navigation in a compact list opens a new screen only on Enter or click.
		if key.String() == "space" && c.Page.Name == "hub" && !m.customizationWide() && slices.Contains(m.workspaceRailIDs(), c.Page.Focus) {
			return nil
		}
		if workspace && !m.targetVisible(c.Page.Focus) {
			return nil
		}
		if c.Page.Focus == customDocument {
			return m.openWorkspaceDocument()
		}
		if c.Page.Focus == customList {
			return m.activateCustomizationRow(c.Page.Selected)
		}
		return m.customizationClick(c.Page.Focus)
	case "a":
		return m.customizationClick(customAdd)
	}
	return nil
}

func (m *Model) moveCustomizationRow(key string, count int) {
	c := &m.profileDialogs.customization
	if count == 0 {
		return
	}
	switch key {
	case "up", "k":
		c.Page.Selected--
	case "down", "j":
		c.Page.Selected++
	case "pgup":
		c.Page.Selected -= 8
	case "pgdown":
		c.Page.Selected += 8
	case "home":
		c.Page.Selected = 0
	case "end":
		c.Page.Selected = count - 1
	}
	c.Page.Selected = min(max(c.Page.Selected, 0), count-1)
	c.Page.Focus = customList
}
