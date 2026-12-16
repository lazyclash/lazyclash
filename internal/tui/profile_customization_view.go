package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type customizationButton struct {
	id, label string
	kind      components.ButtonKind
}

func (m *Model) customizationButtons() []customizationButton {
	c := &m.profileDialogs.customization
	back := customizationButton{customBack, "back", components.ButtonSecondary}
	var buttons []customizationButton
	if c.WorkspacePage() {
		if c.Page.Name != "hub" && !m.workspacePreviewInRail() {
			buttons = append(buttons, customizationButton{customBack, "workspace.back_list", components.ButtonSecondary})
		}
		buttons = append(buttons, customizationButton{customClose, "close", components.ButtonSecondary})
	} else {
		if c.Page.Name == globalOverridePage {
			back.label = "close"
		}
		buttons = append(buttons, back)
	}
	if kind := c.PreviewKind(); kind != "" {
		if label := m.workspaceFullDocumentLabel(); label != "" {
			buttons = append(buttons, customizationButton{customOpenDocument, label, components.ButtonSecondary})
		}
		return append(buttons, customizationButton{customIncrementalEdit, "editor." + kind, components.ButtonPrimary})
	}
	switch c.Page.Name {
	case "confirm":
		kind := components.ButtonDanger
		if c.Confirmation == "delete" {
			kind = components.ButtonDangerConfirm
		}
		return []customizationButton{
			{customBack, "cancel", components.ButtonSecondary}, {customSave, c.Confirmation, kind},
		}
	case "input":
		return []customizationButton{
			{customBack, "cancel", components.ButtonSecondary}, {customSave, "stage", components.ButtonPrimary},
		}
	case "profile":
		return append(buttons, customizationButton{customOverrideEdit, "workspace.edit_local", components.ButtonPrimary})
	case globalOverridePage:
		if _, editable := c.editableOverrideID(); !editable {
			return buttons
		}
		_, present, enabled := c.currentOverride(true)
		label := "workspace.create"
		if present {
			toggle := "workspace.enable"
			if enabled {
				toggle = "workspace.disable"
			}
			buttons = append(buttons, customizationButton{customOverrideToggle, toggle, components.ButtonSecondary},
				customizationButton{customOverrideDelete, "workspace.delete", components.ButtonDanger})
			label = "workspace.edit"
		}
		return append(buttons, customizationButton{customOverrideEdit, label, components.ButtonPrimary})

	}
	if label := m.workspaceFullDocumentLabel(); label != "" {
		buttons = append(buttons, customizationButton{customOpenDocument, label, components.ButtonSecondary})
	}
	switch c.Page.Name {
	case "rules", "proxies", "groups":
		buttons = append(buttons, customizationButton{customAdd, "add", components.ButtonSecondary})
	}
	if c.canSave() && !c.Direct {
		switch c.Page.Name {
		case "hub", "rules", "proxies", "groups":
			buttons = append(buttons, customizationButton{customSave, "save", components.ButtonPrimary})
		}
	}
	return buttons
}

func (m *Model) customizationFocusOrder(hasRows bool) []string {
	if m.profileDialogs.customization.IncrementalPage() {
		return m.incrementalFocusOrder()
	}
	focus := m.workspaceRailIDs()
	c := &m.profileDialogs.customization
	if c.AggregatePreview(m.customizationWide()) && c.Draft.Token != "" {
		for _, tab := range customizationPreviewTabs {
			focus = append(focus, customizationPreviewPrefix+tab)
		}
		focus = append(focus, customDocument)
	} else if hasRows && c.Page.Name != "hub" {
		focus = append(focus, customList)
	}
	if c.Scope() || c.IncrementalPreview() {
		if _, _, available := m.workspaceDocument(); available {
			focus = append(focus, customDocument)
		}
	}
	if c.Page.Name == "input" {
		focus = append(focus, customText)
	}
	if m.workspaceDiffShown() {
		focus = append(focus, customizationDiffLocal, customizationDiffAll)
	}
	for _, button := range m.customizationButtons() {
		focus = append(focus, button.id)
	}
	if item := m.workspaceSaveNotice(); item != nil {
		focus = append(focus, workspaceSaveCloseID(item.ID))
	}
	return focus
}

func (m *Model) customizationTitle() string {
	c := &m.profileDialogs.customization
	if c.Page.Name == "input" {
		return m.tr("customization." + c.Operation)
	}
	if c.Page.Name == "hub" {
		name := m.customizationProfileName()
		if name != "" {
			return m.tr("profile_menu.override") + " · " + name
		}
		return m.tr("profile_menu.override")
	}
	if c.Page.Name == globalOverridePage {
		return m.tr("customization.global")
	}
	return m.tr("customization." + c.Page.Name)
}

func (m *Model) customizationProfileName() string {
	draft := &m.profileDialogs.customization.Draft
	return profile.DisplayName(draft.ProfileName, draft.ProfileID)
}

func (m *Model) customizationDiagnostics() string {
	c := &m.profileDialogs.customization
	var lines []string
	if c.Draft.BuildError != nil {
		lines = append(lines, m.localizeError(c.Draft.BuildError))
	}
	for _, notice := range c.Draft.View.Notices {
		text := m.tr(notice.Code)
		if text == notice.Code {
			text = notice.Message
		}
		lines = append(lines, notice.Path+" · "+text)
	}
	for _, path := range c.Draft.View.Managed {
		field := c.Draft.View.Ownership[path]
		key := "customization.managed"
		switch field.Effective {
		case mihomo.EditSourceTUNDefault:
			key = "customization.managed_tun_default"
		case mihomo.EditSourceTUN:
			key = "customization.managed_tun"
		}
		lines = append(lines, m.tr(key, path, m.customizationSource(field.Input)))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) customizationStatus() (string, string) {
	c := &m.profileDialogs.customization
	switch {
	case m.busy:
		return m.message, theme.Muted
	case m.failure != "":
		return m.failure, theme.Error
	case c.Page.Name == globalOverridePage && !c.Dirty:
		return m.message, theme.Muted
	case !c.WorkspacePage() && c.Draft.BuildError != nil && !c.hasUnstagedYAML():
		return m.localizeError(c.Draft.BuildError), theme.Error
	case c.Dirty || c.hasUnstagedYAML():
		return m.tr("customization.dirty"), theme.Warning
	case m.message != "":
		return m.message, theme.Muted
	case !c.WorkspacePage() && len(c.Draft.View.Notices) != 0:
		return m.tr("customization.notices", len(c.Draft.View.Notices)), theme.Warning
	default:
		return "", theme.Muted
	}
}

func (m *Model) renderCustomization(base string) (string, []layout.Region) {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() {
		return m.renderIncremental(base)
	}
	rows := m.customizationRows()
	width, height := m.width, m.modalHeight()
	wide := m.customizationWide()
	showRail := c.RailVisible(wide)
	if m.canFloatDocument() {
		width, height = min(120, width-10), min(34, height-4)
		if c.Page.Name != "input" && c.Page.Name != "preview" && !showRail && !c.Scope() && !c.IncrementalPreview() {
			height = min(height, max(8, len(rows)+5))
		}
	}
	if width < 24 || height < 7 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	inner := width - 2*components.DialogPadding
	x, paneWidth := components.DialogPadding, inner
	railWidth := inner
	if showRail && wide {
		railWidth = min(34, max(28, inner/3))
		x += railWidth + 3
		paneWidth -= railWidth + 3
	}
	focus := m.customizationFocusOrder(len(rows) != 0)
	if !m.busy && len(focus) > 0 && !slices.Contains(focus, c.Page.Focus) {
		c.Page.Focus = focus[0]
	}
	footer := m.customizationFooter(paneWidth, height-3)
	footerRow := height - len(footer.Lines) - 1
	if footerRow < 3 && !(c.WorkspacePage() && footerRow == 2) {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	put := func(row int, value string) { surface.Put(x, row, layout.Crop(value, paneWidth)) }
	status, ink := m.customizationStatus()
	compactStatus := status != "" && c.Page.Name == "hub" && showRail && !wide && height <= 16
	row := 2
	if showRail || c.Scope() || c.IncrementalPreview() || c.Page.Name == "preview" {
		caption := m.tr("profile_menu.override")
		if c.Page.Name == globalOverridePage {
			caption = m.tr("customization.workspace.global_title")
		} else if name := m.customizationProfileName(); name != "" {
			caption += " · " + name
		}
		header := lipgloss.NewStyle().Bold(true).Render(layout.Crop(caption, inner))
		if c.Page.Name == globalOverridePage {
			if _, present, enabled := c.currentOverride(true); present {
				header = layout.Pair(header, m.overridePreviewStatus(enabled), inner)
			}
		}
		surface.Put(components.DialogPadding, 1, header)
		if !compactStatus && footerRow > 2 {
			surface.Divider(2)
		}
		row = 3
	} else {
		put(1, m.customizationTitle())
	}
	documentEnd := footerRow
	documentPane := c.IncrementalPreview() || c.AggregatePreview(wide) || c.Scope()
	if compactStatus {
		put(2, theme.Render(layout.Clean(status), ink, modalBackground, false))
	} else if status != "" && footerRow-row >= 2 {
		if documentPane {
			documentEnd--
			put(documentEnd, theme.Render(layout.Clean(status), ink, modalBackground, false))
		} else {
			put(row, theme.Render(layout.Clean(status), ink, modalBackground, false))
			row++
		}
	}
	var hits []layout.Region
	if showRail {
		railTop := 3
		if !wide {
			railTop = row
		}
		hits = append(hits, m.paintWorkspaceRail(surface, components.DialogPadding, railTop, railWidth, footerRow-railTop)...)
		if wide {
			for y := railTop; y < footerRow; y++ {
				surface.Put(x-2, y, theme.Render("│", theme.Divider, modalBackground, false))
			}
		}
	}
	if c.IncrementalPreview() && row < footerRow {
		kind := c.PreviewKind()
		if !showRail {
			put(row, theme.Render(m.tr("customization."+workspaceIncrementalTitle(kind)), theme.Accent, modalBackground, false))
			row++
		}
		if row < documentEnd {
			if _, _, available := m.workspaceDocument(); available {
				hits = append(hits, m.paintWorkspaceDocument(surface, x, row, paneWidth, documentEnd-row)...)
			} else {
				paintCustomizationEmpty(surface, x, row, paneWidth, documentEnd-row, m.tr("customization.workspace.empty_"+kind), "")
			}
		}
	}
	switch c.Page.Name {
	case "hub", "preview":
		if c.AggregatePreview(wide) && c.Draft.Token != "" {
			hits = append(hits, m.paintWorkspacePreview(surface, x, row, paneWidth, documentEnd-row)...)
		}
	case "profile", globalOverridePage:
		if documentEnd > row {
			hits = append(hits, m.paintOverrideScope(surface, x, row, paneWidth, documentEnd-row)...)
		}
	case "confirm":
		message := "customization.confirm." + c.Confirmation
		if c.Confirmation == "delete" {
			message = "customization.confirm.delete_global"
		}
		for _, line := range strings.Split(layout.Wrap(m.tr(message), inner), "\n") {
			if row >= footerRow {
				break
			}
			put(row, line)
			row++
		}
	case "input":
		if footerRow-row >= 2 {
			put(row, theme.Render(layout.Crop(m.tr("customization.input."+c.Operation), inner), theme.Muted, modalBackground, false))
			row++
		}
		if footerRow > row {
			style := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.Foreground)).Background(lipgloss.Color(modalBackground))
			state := textarea.StyleState{Base: style, Text: style, CursorLine: style, Placeholder: style.Foreground(lipgloss.Color(theme.Muted))}
			c.text.SetStyles(textarea.Styles{Focused: state, Blurred: state, Cursor: textarea.CursorStyle{Color: lipgloss.Color(theme.Focus)}})
			frameHeight := 0
			if footerRow-row >= 3 {
				frameHeight = 2
			}
			c.text.SetWidth(inner - 2*frameHeight)
			c.text.SetHeight(footerRow - row - frameHeight)
			lines := strings.Split(c.text.View(), "\n")
			if frameHeight != 0 {
				edge := components.InputBorder(c.Page.Focus == customText, m.hover == customText, false)
				lines = components.InputFrame(lines, inner, edge, modalBackground)
			}
			block := layout.Block{Lines: lines[:min(len(lines), footerRow-row)]}
			if !m.busy {
				block.Targets = []layout.Region{{ID: customText, W: inner, H: len(block.Lines)}}
			}
			hits = append(hits, surface.PutBlock(components.DialogPadding, row, block)...)
		}
	default:
		available := footerRow - row
		if available > 0 && !c.IncrementalPreview() {
			hits = append(hits, m.paintCustomizationRows(surface, x, row, paneWidth, available, rows, put)...)
		}
	}
	hits = append(hits, surface.PutBlock(x, footerRow, footer)...)
	return surface.Render(base), hits
}

func (m *Model) customizationFooter(width, maxRows int) layout.Block {
	if m.busy {
		return layout.Block{}
	}
	focus := m.profileDialogs.customization.Page.Focus
	var actions []components.FooterButton
	for _, button := range m.customizationButtons() {
		actions = append(actions, m.modalButton(button.id, m.tr("customization."+button.label), button.kind, focus))
	}
	footer := components.FooterButtons(width, actions...)
	if m.workspaceDiffShown() {
		control := m.workspaceDiffScopeControl(false)
		if control.Rows(width) > 1 {
			control = m.workspaceDiffScopeControl(true)
		}
		scoped := segmentedWorkspaceFooter(width, control, actions...)
		if len(scoped.Lines) <= maxRows {
			return scoped
		}
	}
	return footer
}

func segmentedWorkspaceFooter(width int, control components.Segmented, actions ...components.FooterButton) layout.Block {
	if len(actions) > 0 {
		control.Reserve = 1 // Gap between the segments and the trailing actions.
		for _, action := range actions {
			control.Reserve += action.Width()
		}
	}
	return splitWorkspaceFooter(width, control.Layout(width), actions...)
}

// splitWorkspaceFooter lets editor tools use the left edge without moving
// the normal actions on the right; stack the groups when they do not fit.
func splitWorkspaceFooter(width int, left layout.Block, actions ...components.FooterButton) layout.Block {
	if len(left.Lines) == 1 && len(actions) > 0 {
		// Reserve the tools before allocating optional padding on the right.
		room := width - ansi.StringWidth(left.Lines[0]) - 1
		if room >= actions[0].Width() {
			if right := components.FooterButtons(room, actions...); len(right.Lines) == 1 {
				return components.Join(1, left, right)
			}
		}
	}
	left.Append(components.FooterButtons(width, actions...))
	return left
}

func (m *Model) paintCustomizationRows(surface components.Surface, x, row, inner, available int, items []customizationItem, put func(int, string)) []layout.Region {
	c := &m.profileDialogs.customization
	if len(items) == 0 {
		if c.Page.Name != "hub" || c.Draft.Token != "" {
			put(row, theme.Render(m.tr("customization.empty"), theme.Muted, modalBackground, false))
		}
		return nil
	}
	c.Page.Selected = min(c.Page.Selected, len(items)-1)
	c.Page.Top = min(max(c.Page.Top, c.Page.Selected-available+1), c.Page.Selected)
	c.Page.Top = min(c.Page.Top, max(len(items)-available, 0))
	var hits []layout.Region
	for index := c.Page.Top; index < min(len(items), c.Page.Top+available); index++ {
		item := items[index]
		id := customizationAction(index)
		marker, bg := "  ", modalBackground
		if index == c.Page.Selected && m.dialogPointer.Keyboard(c.Page.Focus) == customList {
			marker, bg = components.IconFocus+" ", theme.SelectionBackground
		} else if m.hover == id {
			bg = theme.SelectionBackground
		}
		note := layout.Crop(item.note, max(0, (inner-3)/3))
		space := inner - ansi.StringWidth(note) - 2
		line := theme.Render(marker+layout.Pad(layout.Crop(item.label, space), space), theme.Foreground, bg, false)
		if note != "" {
			line += theme.Render(note, theme.Muted, bg, false)
		}
		put(row, line)
		if !m.busy {
			hits = append(hits, surface.PutBlock(x, row, layout.Block{
				Targets: []layout.Region{{ID: id, W: inner, H: 1}},
			})...)
		}
		row++
	}
	return hits
}

func (m *Model) customizationHelp() string {
	c := &m.profileDialogs.customization
	if m.busy {
		if c.IncrementalPage() && m.job == "profile.customization.save" {
			return ""
		}
		return m.tr("navigation.hints.busy")
	}
	if c.IncrementalPage() {
		if c.Page.Focus == incrementalMemberRows {
			return m.incrementalLabel("member_keys")
		}
		if c.Page.Focus == incrementalYAMLText {
			return m.incrementalLabel("yaml_keys")
		}
		if c.Page.Focus == customList {
			if c.incrementalRuleActionsVisible() {
				return m.incrementalLabel("rule_list_keys")
			}
			if c.incrementalOutboundActionsVisible() {
				return m.incrementalLabel("outbound_list_keys")
			}
		}
		return m.incrementalLabel("keys")
	}
	if c.Page.Focus == customDocument {
		if label := m.workspaceFullDocumentLabel(); label != "" {
			if c.Scope() {
				return m.tr("customization.workspace.document_keys")
			}
			if m.targetVisible(customOpenDocument) {
				return m.tr("customization.workspace.document_action_keys", m.tr("customization."+label))
			}
		}
		return m.tr("customization.workspace.scroll_keys")
	}
	if c.Scope() {
		if c.Page.Name == globalOverridePage && c.Depth() == 0 {
			return m.tr("customization.workspace.global_keys")
		}
		return m.tr("customization.workspace.scope_keys")
	}
	if c.Page.Name == "input" {
		return m.tr("customization.input_keys")
	}
	if c.Page.Name == "rules" || c.Page.Name == "proxies" || c.Page.Name == "groups" {
		return m.tr("customization.list_keys")
	}
	return m.tr("customization.keys")
}

func (m *Model) customizationWheel(wheel tea.MouseWheelMsg) {
	key := ""
	switch wheel.Button {
	case tea.MouseWheelUp:
		key = "up"
	case tea.MouseWheelDown:
		key = "down"
	}
	if key != "" && !m.busy && !m.quitting && m.profileDialogs.customization.Page.Name != "input" {
		c := &m.profileDialogs.customization
		if c.IncrementalPage() {
			m.hover = ""
			delta := 1
			if key == "up" {
				delta = -1
			}
			for _, target := range m.targets {
				if wheel.X >= target.X && wheel.X < target.X+target.W && wheel.Y >= target.Y && wheel.Y < target.Y+target.H {
					if strings.HasPrefix(target.ID, "customization.row.") || target.ID == customList {
						m.focusIncremental(customList)
						m.moveIncrementalSelection(key, delta)
						return
					}
					if strings.HasPrefix(target.ID, incrementalMemberPrefix) {
						m.focusIncremental(incrementalMemberRows)
						m.moveIncrementalSelection(key, delta)
						return
					}
				}
			}
			m.scrollIncremental(delta * 3)
			return
		}
		for _, target := range m.targets {
			if target.ID == customDocument && wheel.X >= target.X && wheel.X < target.X+target.W && wheel.Y >= target.Y && wheel.Y < target.Y+target.H {
				c.inline.view, _ = c.inline.view.Update(wheel)
				return
			}
		}
		if c.Page.Name == "hub" || m.workspacePreviewInRail() {
			m.hover = ""
			m.customizationHomeDirection(key)
			return
		}
		m.moveCustomizationRow(key, len(m.customizationRows()))
	}
}
