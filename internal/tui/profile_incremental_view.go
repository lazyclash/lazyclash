package tui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) incrementalButton(id, label string, kind widget.ButtonKind) widget.ButtonSpec {
	return m.modalButton(id, label, kind, m.profileDialogs.customization.Page.Focus)
}

func (m *Model) incrementalModeTabs() widget.Segmented {
	c := &m.profileDialogs.customization
	selected := incrementalFormTab
	if c.incremental.mode == incrementalYAMLMode {
		selected = incrementalYAMLTab
	}
	return widget.Segmented{Shape: m.controlShape(), Surface: modalBackground,
		Items: []widget.Segment{
			{ID: incrementalFormTab, Label: m.incrementalLabel("form_tab")},
			{ID: incrementalYAMLTab, Label: m.incrementalLabel("yaml_tab")},
		},
		Selected: selected, PointerFocus: m.dialogPointer, Focused: c.Page.Focus, Hovered: m.hover,
		Disabled: m.busy || m.quitting || c.Draft.Token == "", Plain: m.lowColor(),
	}
}

func (m *Model) incrementalYAMLCanZoom() bool {
	// Mid-width views can also reclaim the two rows above the editor.
	return m.canFloatDocument() || m.width >= 60 && m.height >= 24
}

func (m *Model) renderIncremental(base string) (string, []layout.Region) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	width, height := m.width, m.modalHeight()
	editingYAML := e.mode == incrementalYAMLMode
	expanded := editingYAML && e.yamlZoomed
	wide := m.canFloatDocument() && !expanded
	headerRows := 0
	if wide {
		width, height = min(120, width-10), min(34, height-4)
		if frame.SidebarVisible(m.width, m.height) {
			width = min(width, m.width-frame.SidebarWidth-2)
		}
	} else if !expanded && width >= 60 && m.height >= 24 {
		headerRows = 2
		height -= headerRows
	}
	if width < 28 || height < 10 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	const pad = widget.DialogPadding
	inner := width - 2*pad
	showList := !editingYAML
	left, right := inner, 0
	if wide && showList {
		left = (inner - 3) / 2
		right = inner - left - 3
	}
	caption := m.incrementalLabel(c.Page.Name)
	if name := m.customizationProfileName(); name != "" {
		caption += "  ·  " + name
	}
	tabs := m.incrementalModeTabs()
	tabs.Reserve = ansi.StringWidth(caption) + 1
	mode := tabs.Layout(inner)
	tabWidth := lipgloss.Width(mode.Lines[0])
	buttons := m.incrementalFooterButtons()
	actions := widget.FooterButtons(inner, buttons...)
	if editingYAML && c.Draft.Token != "" && !m.busy && !m.quitting {
		showZoom := expanded || m.incrementalYAMLCanZoom()
		if !showZoom && c.Page.Focus == yamlToolZoom {
			m.focusIncremental(incrementalYAMLText)
		}
		actions = m.yamlFooter(inner, c.Page.Focus, yamlFooterTools{editable: true, showZoom: showZoom, zoomed: expanded}, buttons...)
	}
	footerRow := height - max(1, len(actions.Lines)) - 1
	bodyTop := 1 + len(mode.Lines)
	status, statusColor := m.customizationStatus()
	if !m.busy && m.failure == "" && c.Draft.BuildError == nil && !c.hasUnstagedYAML() && (c.Dirty || m.message == "") && c.Page.Name == "rules" &&
		slices.ContainsFunc(c.Draft.View.Notices, func(notice mihomo.EditNotice) bool { return notice.Code == "diagnostic.edits.afterMatch" }) {
		status, statusColor = m.tr("diagnostic.edits.afterMatch"), theme.Warning
	}
	if !m.busy {
		if warning := m.incrementalDeleteWarning(); warning != "" {
			status, statusColor = warning, theme.Warning
		}
	}
	// Keep the editor viewport stable while a preview starts or finishes.
	reserveStatus := status != "" || showList
	if reserveStatus {
		footerRow--
	}
	bodyHeight := footerRow - bodyTop
	if bodyHeight < 2 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	surface := m.newModalSurface(width, height)
	if headerRows > 0 {
		bounds := surface.Bounds
		bounds.Y = headerRows
		surface = widget.NewSurface(bounds, m.width, m.height, modalBackground, false)
	}

	var hits []layout.Region
	hits = append(hits, surface.PutBlock(pad+inner-tabWidth, 1, mode)...)
	captionWidth := max(1, inner-tabWidth-1)
	surface.Put(pad, 1, lipgloss.NewStyle().Bold(true).Render(layout.Crop(caption, captionWidth)))

	if c.Draft.Token != "" {
		editor := m.incrementalEditorBlock(left, bodyHeight, wide)
		if showList && wide {
			for i := bodyTop; i < footerRow; i++ {
				surface.Put(pad+left+1, i, theme.Render("│", theme.Divider, modalBackground, false))
			}
			list := m.incrementalListBlock(right, bodyHeight, true)
			hits = append(hits, surface.PutBlock(pad+left+3, bodyTop, list)...)
		} else if showList {
			editor.Lines = append(editor.Lines, theme.Render(strings.Repeat("─", left), theme.Divider, modalBackground, false))
			editor.Append(m.incrementalListBlock(left, bodyHeight-len(editor.Lines), false))
		}
		e.pageSize = bodyHeight
		e.scrollMax = max(0, len(editor.Lines)-bodyHeight)
		e.scroll = min(e.scroll, e.scrollMax)
		if e.followFocus {
			m.revealIncrementalFocus(editor, bodyHeight)
		}
		for _, target := range editor.Targets {
			if e.area(target.ID) != nil {
				// PositionAt handles the line numbers inside the textarea's padding.
				e.areaOrigin.X = surface.Bounds.X + pad + target.X + document.TextareaInset
				e.areaOrigin.Y = surface.Bounds.Y + bodyTop + target.Y - e.scroll
				break
			}
		}
		hits = append(hits, surface.PutBlock(pad, bodyTop, sliceIncrementalBlock(editor, left, e.scroll, bodyHeight))...)
	}
	if status != "" {
		surface.Put(pad, footerRow, theme.Render(layout.Crop(layout.Clean(status), inner), statusColor, modalBackground, false))
	}
	if reserveStatus {
		footerRow++
	}
	hits = append(hits, surface.PutBlock(pad, footerRow, actions)...)
	if m.busy {
		hits = nil
	}
	if wide && frame.SidebarVisible(m.width, m.height) && surface.Bounds.X < frame.SidebarWidth {
		// A centered dialog can cut through the navigation at intermediate widths.
		// Use a uniform backdrop beside the dialog so partial labels never show.
		row := theme.Backdrop(strings.Repeat(" ", m.width))
		band := strings.Repeat(row+"\n", height-1) + row
		base = layout.Overlay(base, band, 0, surface.Bounds.Y, m.width, m.height)
	}
	screen := surface.Render(base)
	if m.menu.IsOpen() && m.ownsIncrementalMenu() {
		m.reanchorMenu(hits)
		screen = m.renderMenu(screen, surface.Bounds.Y+bodyTop+bodyHeight)
	}
	return screen, hits
}

func (m *Model) incrementalFooterButtons() []widget.ButtonSpec {
	saving := m.busy && m.job == "profile.customization.save"
	if m.busy && !saving {
		return nil
	}
	cancel := m.incrementalButton(customBack, m.tr("customization.cancel"), widget.ButtonSecondary)
	cancel.Options.Disabled = saving
	save := m.incrementalButton(customSave, m.tr("customization.save"), widget.ButtonPrimary)
	save.Options.Disabled = saving || !m.profileDialogs.customization.canSave()
	if !saving && m.profileDialogs.customization.incremental.blockedDelete != nil {
		references := m.incrementalButton(incrementalReferences, m.incrementalLabel("view_references"), widget.ButtonModalAccent)
		return []widget.ButtonSpec{references, cancel, save}
	}
	return []widget.ButtonSpec{cancel, save}
}

func sliceIncrementalBlock(block layout.Block, width, offset, height int) layout.Block {
	start := min(offset, len(block.Lines))
	var result layout.Block
	for _, line := range block.Lines[start:min(len(block.Lines), start+height)] {
		result.Lines = append(result.Lines, layout.Crop(line, width))
	}
	for _, target := range block.Targets {
		if hit, ok := layout.Clip(target, 0, offset, width, height); ok {
			hit.Y -= offset
			result.Targets = append(result.Targets, hit)
		}
	}
	return result
}

func (m *Model) revealIncrementalFocus(block layout.Block, height int) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	id := c.incrementalFocusTarget()
	if id == overrides.ListID {
		row := overrides.RowID(c.Page.Selected)
		if slices.ContainsFunc(block.Targets, func(target layout.Region) bool { return target.ID == row }) {
			id = row
		}
	}
	for _, target := range block.Targets {
		if target.ID == id {
			e.scroll = min(e.scrollMax, max(0, min(e.scroll, target.Y), target.Y+target.H-height))
			return
		}
	}
}

func (m *Model) incrementalEditorBlock(width, depth int, roomy bool) layout.Block {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.mode == incrementalYAMLMode {
		return m.incrementalYAMLBlock(width, depth)
	}
	var form layout.Block
	addField := func(field layout.Block) {
		form.Append(field)
		if roomy {
			form.Blank()
		}
	}
	switch c.Page.Name {
	case "rules":
		addField(m.incrementalField(incrementalRuleType, "rule_type", "", width))
		addField(m.incrementalField(incrementalRuleContent, "rule_content", "", width))
		addField(m.incrementalField(incrementalPolicy, "policy", "", width))
	case "proxies":
		rows := 3
		if roomy {
			rows = min(7, max(3, depth-8))
		}
		lines := document.TextareaLines(&e.links, theme.Panel, width, rows)
		form.Append(layout.Block{
			Lines:   lines,
			Targets: []layout.Region{{ID: incrementalLinks, W: width, H: len(lines)}},
		})
	case "groups":
		addField(m.incrementalField(incrementalGroupType, "group_type", "", width))
		addField(m.incrementalField(incrementalGroupName, "group_name", "", width))
		members := strings.Join(e.Members, "、")
		if members == "" {
			members = m.incrementalLabel("choose_members")
		}
		addField(m.incrementalField(incrementalMembers, "members", members, width))
		if e.picking {
			form.Append(m.incrementalPicker(width))
			return form
		}
	}
	if c.Page.Name == "proxies" {
		for _, hint := range strings.Split(layout.Wrap(m.incrementalLabel("links_hint"), width), "\n") {
			form.Lines = append(form.Lines, theme.Render(hint, theme.Muted, modalBackground, false))
		}
	} else if !roomy {
		form.Blank()
	}
	form.Append(m.incrementalAddButtons(width))
	return form
}

func (m *Model) incrementalField(id, key, value string, width int) layout.Block {
	c := &m.profileDialogs.customization
	e := &c.incremental
	label := m.incrementalLabel(key)
	labelWidth := min(16, max(10, width/3), width/2)
	fieldWidth := max(1, width-labelWidth)
	marker, bg := "  ", theme.Panel
	focus := c.Page.Focus
	if e.input(id) == nil {
		focus = m.dialogPointer.Keyboard(focus)
	}
	if focus == id && !m.busy && !m.menu.SelectOpen(id) {
		marker = theme.Render(widget.IconFocus+" ", theme.Focus, modalBackground, false)
		bg = theme.SelectionBackground
	}
	head := layout.Pad(marker+label, labelWidth)
	if choice, choices := c.incrementalChoice(id); choice != nil || id == incrementalMembers {
		expanded := m.menu.SelectOpen(id)
		options := widget.ButtonOptions{
			Surface: modalBackground, Hovered: m.hover == id, Disabled: m.busy || len(choices) == 0, Plain: m.lowColor(),
		}
		if id == incrementalMembers {
			// The inline member picker shares the field face, not the single-choice menu.
			options.Disabled = m.busy
			expanded = e.picking
		} else {
			value = *choice
		}
		selector := widget.Select{Icons: m.icons(), Value: value, Layout: widget.SelectField}
		face, hit := selector.Render(id, options, expanded, fieldWidth)
		block := layout.Block{Lines: []string{head + face}}
		if hit.H > 0 {
			if id == incrementalMembers {
				hit.W = width
			} else {
				hit.X += labelWidth
			}
			block.Targets = []layout.Region{hit}
		}
		return block
	}
	if input := e.input(id); input != nil {
		input.SetWidth(max(1, fieldWidth-3))
		widget.StyleInput(input, bg, false)
		value = input.View()
	}
	face := theme.Render(layout.Pad(" "+value, fieldWidth), theme.Foreground, bg, false)
	return layout.Block{Lines: []string{head + face}, Targets: []layout.Region{{ID: id, W: width, H: 1}}}
}

func (m *Model) incrementalAddButtons(width int) layout.Block {
	page := m.profileDialogs.customization.Page.Name
	prepend := m.incrementalButton(incrementalPrepend, m.icons().Prefix(widget.IconPrepend)+m.incrementalLabel("prepend_"+page), widget.ButtonModalAccent)
	appendButton := m.incrementalButton(incrementalAppend, m.icons().Prefix(widget.IconAppend)+m.incrementalLabel("append_"+page), widget.ButtonModalAccent)
	disabled := !m.canAddIncremental()
	for _, button := range []*widget.ButtonSpec{&prepend, &appendButton} {
		button.Options.Compact = true
		button.Options.Disabled = disabled
	}
	// Compact footer buttons leave one cell between faces. Give the group
	// just that much space so the existing trailing layout starts at column 0.
	pair := widget.FitButtons(width-1, prepend, appendButton)
	if pairWidth := pair[0].Width() + 1 + pair[1].Width(); pairWidth <= width {
		return widget.FooterButtons(pairWidth, prepend, appendButton)
	}
	var block layout.Block
	for _, button := range []widget.ButtonSpec{prepend, appendButton} {
		block.Append(widget.FooterButtons(min(width, button.Width()), button))
	}
	return block
}

func (m *Model) incrementalPicker(width int) layout.Block {
	c := &m.profileDialogs.customization
	e := &c.incremental
	block := m.incrementalField(incrementalMemberQuery, "filter", "", width)
	names := c.incrementalCandidates()
	if len(names) == 0 {
		block.Lines = append(block.Lines, m.tr("customization.empty"))
	}
	e.memberIndex = min(e.memberIndex, max(0, len(names)-1))
	e.memberTop = min(max(0, e.memberIndex-4, e.memberTop), e.memberIndex)
	for i := e.memberTop; i < min(len(names), e.memberTop+5); i++ {
		name := names[i]
		check := "[ ] "
		if slices.Contains(e.Members, name) {
			check = "[x] "
		}
		id := incrementalMemberPrefix + name
		label := layout.Clean(name)
		bg, prefix := theme.Panel, "  "
		if m.dialogPointer.Keyboard(c.Page.Focus) == incrementalMemberRows && e.memberIndex == i {
			bg = theme.SelectionBackground
			prefix = theme.Render(widget.IconFocus+" ", theme.Focus, bg, false)
		} else if m.hover == id {
			bg = theme.ButtonHoverBackground
		}
		block.Append(layout.Block{
			Lines:   []string{theme.Render(layout.Pad(prefix+check+label, width), theme.Foreground, bg, false)},
			Targets: []layout.Region{{ID: id, W: width, H: 1}},
		})
	}
	block.Append(widget.FooterButtons(width, m.incrementalButton(incrementalMemberDone, m.incrementalLabel("members_done"), widget.ButtonPrimary)))
	return block
}

func (m *Model) incrementalYAMLBlock(width, depth int) layout.Block {
	c := &m.profileDialogs.customization
	lines := c.incremental.yaml.Lines(width, depth)
	return layout.Block{
		Lines:   lines,
		Targets: []layout.Region{{ID: incrementalYAMLText, W: width, H: len(lines)}},
	}
}

func (m *Model) incrementalListHeader(width int) (layout.Block, []int, int) {
	c := &m.profileDialogs.customization
	filtered, err := m.incrementalMatches()
	total := len(c.Outbounds())
	if c.Page.Name == "rules" {
		total = len(c.Rules())
	}
	return m.incrementalSearchBar(width, len(filtered), total, err), filtered, total
}

func (m *Model) incrementalListBlock(width, limit int, roomy bool) layout.Block {
	c := &m.profileDialogs.customization
	block, filtered, total := m.incrementalListHeader(width)
	list := overrides.ListView{
		Focus: m.dialogPointer.Keyboard(c.Page.Focus), Hover: m.hover,
		Icons: m.icons(), Plain: m.lowColor(), Roomy: roomy,
		Actions: c.rowActions(), Fallback: m.incrementalLabel("fallback"),
	}
	return list.Render(&c.Workspace, block, filtered, total, width, limit)
}
