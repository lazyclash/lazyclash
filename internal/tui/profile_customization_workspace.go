package tui

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

const (
	customizationWideWidth     = 110
	customizationPreviewPrefix = "customization.preview."
	customizationRailPrefix    = "customization.rail."
	customizationRailPreview   = "customization.rail-preview"
	workspacePreviewByteLimit  = 96 << 10
)

const (
	workspaceGlobalItem = iota
	workspaceProfileItem
	workspaceRulesItem
	workspaceProxiesItem
	workspaceGroupsItem
)

const (
	workspacePreviewItem = -1 - iota
	workspaceProfileHeading
	workspaceGlobalDivider
)

// Keep display, hit testing and keyboard navigation in the same order.
// Headings and separators are not focus targets.
var workspaceRailRows = [...]int{
	workspacePreviewItem, workspaceProfileHeading, workspaceProfileItem,
	workspaceRulesItem, workspaceProxiesItem, workspaceGroupsItem,
	workspaceGlobalDivider, workspaceGlobalItem,
}

func workspaceRailID(home bool, row int) string {
	switch row {
	case workspacePreviewItem:
		if home {
			return customizationRailPreview
		}
		return customBack
	case workspaceProfileHeading, workspaceGlobalDivider:
		return ""
	default:
		return customizationRailAction(home, row)
	}
}

func customizationRailAction(home bool, index int) string {
	if home {
		return overrides.RowID(index)
	}
	return customizationRailPrefix + strconv.Itoa(index)
}

var customizationPreviewTabs = [...]string{"source", "effective", "diff", "diagnostics"}

// Use the same concise type in the rail, a narrow detail, and the expanded
// document. The editor's action title remains separate.
func workspaceIncrementalTitle(kind string) string {
	if kind == "groups" {
		return "workspace.proxy_groups"
	}
	return kind
}

func (m *Model) customizationWide() bool {
	return m.width >= customizationWideWidth && m.modalHeight() >= 15
}

// A wide workspace can already be browsing the aggregate pane inline.
// Keep that pane active on resize, instead of dropping back to the narrow list.
func (m *Model) keepWorkspacePreviewOnResize(wasWide bool) {
	c := &m.profileDialogs.customization
	if !wasWide || m.customizationWide() || c.Page.Name != "hub" || m.form != customizationForm && c.viewerTitle == "" {
		return
	}
	focus := c.Page.Focus
	if focus != customDocument && focus != customOpenDocument && focus != customClose && !workspaceDiffScopeID(focus) && !strings.HasPrefix(focus, customizationPreviewPrefix) {
		return
	}
	c.Page.Focus = customizationRailPreview
	c.Open("preview", focus)
}

func (m *Model) workspacePreviewInRail() bool {
	c := &m.profileDialogs.customization
	return m.customizationWide() && c.RailVisible(true)
}

func (m *Model) workspaceRailIDs() []string {
	c := &m.profileDialogs.customization
	if !c.RailVisible(m.customizationWide()) {
		return nil
	}
	var ids []string
	home := c.Page.Name == "hub"
	for _, row := range workspaceRailRows {
		if id := workspaceRailID(home, row); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *customizationEditor) currentOverride(global bool) (raw []byte, present, enabled bool) {
	if global {
		if c.Page.Name == globalOverridePage {
			if c.global == nil {
				return nil, false, false
			}
			return c.global.Bytes, len(c.global.Bytes) != 0, c.global.OverrideEnabled
		}
		return c.Draft.GlobalOverride, c.Draft.HasGlobalOverride, c.Draft.GlobalOverrideEnabled
	}
	return c.Draft.ProfileOverride, c.Draft.HasProfileOverride, c.Draft.ProfileOverrideEnabled
}

func (m *Model) customizationRail() []customizationItem {
	c := &m.profileDialogs.customization
	if c.Draft.Token == "" {
		return nil
	}
	rows := m.customizationItems(globalOverridePage, "profile", "rules", "proxies", "groups")
	rows[workspaceGroupsItem].label = m.tr("customization." + workspaceIncrementalTitle("groups"))
	rows[workspaceGlobalItem].label = m.tr("customization.global_menu")
	rows[workspaceProfileItem].label = m.tr("customization.workspace.profile_yaml")
	for _, i := range []int{workspaceGlobalItem, workspaceProfileItem} {
		_, present, enabled := c.currentOverride(i == workspaceGlobalItem)
		if i == workspaceGlobalItem && present {
			rows[i].note = m.customizationOverrideStatus(true, enabled)
		} else {
			rows[i].note = m.localOverrideStatus(present, enabled)
		}
	}
	return rows
}

func (c *customizationEditor) syncRailFocus() {
	if index, ok := overrides.RowIndex(c.Page.Focus); ok {
		c.Page.Selected = index
	}
}

func (m *Model) customizationHomeDirection(key string) bool {
	c := &m.profileDialogs.customization
	delta := 0
	switch key {
	case "up", "k", "left", "h":
		delta = -1
	case "down", "j", "right", "l":
		delta = 1
	case "home":
		delta = -len(m.customizationRail()) - 1
	case "end":
		delta = len(m.customizationRail()) + 1
	default:
		return false
	}
	if tab, ok := strings.CutPrefix(c.Page.Focus, customizationPreviewPrefix); ok {
		i := max(0, slices.Index(customizationPreviewTabs[:], tab))
		c.Page.Focus = customizationPreviewPrefix + customizationPreviewTabs[min(max(0, i+delta), len(customizationPreviewTabs)-1)]
		return true
	}
	ids := m.workspaceRailIDs()
	if len(ids) == 0 {
		return false
	}
	i := slices.Index(ids, c.Page.Focus)
	if i < 0 {
		return false
	}
	next := min(max(0, i+delta), len(ids)-1)
	if m.customizationWide() && i != next {
		if ids[next] == workspaceRailID(c.Page.Name == "hub", workspaceGlobalItem) {
			c.Page.Focus = ids[next] // A link opens only on activation.
			return true
		}
		if next > 0 {
			for _, row := range workspaceRailRows {
				if row >= 0 && workspaceRailID(c.Page.Name == "hub", row) == ids[next] {
					m.selectWorkspaceDetail(row, true)
					return true
				}
			}
		}
		if c.Page.Name != "hub" {
			c.Back()
			c.Page.Focus = customizationRailPreview
			return true
		}
	}
	c.Page.Focus = ids[next]
	if c.Page.Name == "hub" {
		c.syncRailFocus()
	}
	return true
}

func (m *Model) workspaceDiagnosticCount() int {
	c := &m.profileDialogs.customization
	count := len(c.Draft.View.Notices) + len(c.Draft.View.Managed)
	if c.Draft.BuildError != nil {
		count++
	}
	return count
}

// The full viewer uses the same byte source, including a disabled layer's saved YAML.
func (m *Model) workspaceDocument() (title string, raw []byte, available bool) {
	c := &m.profileDialogs.customization
	if c.Scope() {
		raw, available, _ = c.currentOverride(c.Page.Name != "profile")
		return "workspace.saved_yaml", raw, available
	}
	if kind := c.PreviewKind(); kind != "" {
		raw = []byte(c.SavedIncrementalYAML())
		return workspaceIncrementalTitle(kind), raw, len(raw) != 0
	}
	if !c.AggregatePreview(m.customizationWide()) {
		return "", nil, false
	}
	switch c.PreviewTab {
	case "source":
		return "source", c.Draft.Source, len(c.Draft.Source) != 0
	case "effective":
		return "effective", c.Draft.Effective, len(c.Draft.Effective) != 0
	case "diff":
		_, _, _, available := m.workspaceDiffInputs()
		return "diff", nil, available
	case "diagnostics":
		return "diagnostics", nil, m.workspaceDiagnosticCount() > 0
	}
	return "", nil, false
}

// An enlarged viewer is useful for diffs or configs actually cut by the
// preview's byte cap. Ordinary viewport scrolling does not need another view.
func (m *Model) workspaceFullDocumentLabel() string {
	title, raw, available := m.workspaceDocument()
	if !available {
		return ""
	}
	switch title {
	case "workspace.saved_yaml":
		return "workspace.open_document"
	case "diff":
		return "workspace.expand_view"
	default:
		if workspacePreviewLimited(len(raw)) {
			return "workspace.expand_view"
		}
	}
	return ""
}

func (m *Model) openWorkspaceDocument() tea.Cmd {
	if m.workspaceFullDocumentLabel() == "" ||
		!m.profileDialogs.customization.Scope() && !m.targetVisible(customOpenDocument) {
		return nil
	}
	title, raw, _ := m.workspaceDocument()
	return m.openCustomizationPreview(title, raw)
}

func (m *Model) workspaceRailLabel(index int, item customizationItem, bg string, width int) string {
	c := &m.profileDialogs.customization
	label, note := item.label, ""
	fits := func(left, right string) bool {
		return ansi.StringWidth(left)+ansi.StringWidth(right)+1 <= width
	}
	switch index {
	case workspacePreviewItem:
		if count := m.workspaceDiagnosticCount(); count > 0 {
			badge := strconv.Itoa(count)
			if fits(label, badge) {
				note = theme.Render(badge, theme.Warning, bg, false)
			}
		}
	case workspaceGlobalItem, workspaceProfileItem:
		ink := theme.Muted
		if _, _, enabled := c.currentOverride(index == workspaceGlobalItem); enabled {
			ink = theme.Success
		}
		if !fits(label, item.note) {
			if index == workspaceGlobalItem {
				label = m.tr("customization.scope.global")
			} else {
				label = "YAML"
			}
		}
		note = theme.Render(layout.Crop(item.note, max(0, width)), ink, bg, false)
	default:
		note = m.workspaceOperationNote(c.Saved.Counts[index-workspaceRulesItem], label, bg, width)
	}
	return layout.Pair(label, note, width)
}

func (m *Model) paintWorkspaceRail(surface widget.Surface, x, y, width, height int) []layout.Region {
	c := &m.profileDialogs.customization
	items := m.customizationRail()
	if len(items) == 0 || height < 1 {
		return nil
	}
	home := c.Page.Name == "hub"
	// Only spread the list if every item, heading and both outer edges fit.
	// The scroll offset always counts entries, never decorative spacers.
	spaced := height >= 2*len(workspaceRailRows)+1
	var rail layout.Block
	var highlights []widget.RowArea
	tile := func(index int) {
		id := workspaceRailID(home, index)
		var item customizationItem
		var selected bool
		if index == workspacePreviewItem {
			item.label = m.tr("customization.workspace.preview")
			selected = c.AggregatePreview(m.customizationWide())
		} else {
			item = items[index]
			selected = c.Page.Name == item.action || c.PreviewKind() == item.action
		}
		focus := m.dialogPointer.Keyboard(c.Page.Focus)
		bg, icon := m.modalRows().Surface(id, focus), " "
		if selected {
			bg = theme.ModalRowSelected
		}
		if focus == id {
			icon = widget.IconFocus
		} else if selected && m.lowColor() {
			icon = "*"
		}
		marker := theme.Render(icon, theme.Focus, bg, false)
		indent := 0
		if index >= workspaceProfileItem && width >= 30 {
			indent = 2
		}
		var detail string
		if index == workspaceGlobalItem {
			detail = m.icons().Slot(widget.IconDetail)
		}
		titleWidth := width - 4 - indent - ansi.StringWidth(detail)
		body := " " + marker + strings.Repeat(" ", 1+indent) + m.workspaceRailLabel(index, item, bg, titleWidth)
		if detail != "" {
			body += " " + theme.Render(detail, theme.Muted, bg, false)
		}
		hit := layout.Region{ID: id, Y: len(rail.Lines), W: width, H: 1}
		rail.Lines = append(rail.Lines, theme.Render(layout.Pad(body, width), theme.Foreground, bg, false))
		if spaced && !m.lowColor() && bg != modalBackground {
			highlights = append(highlights, widget.RowArea{Region: hit, Surface: bg})
		}
		if !m.busy {
			rail.Targets = append(rail.Targets, hit)
		}
	}
	for i, item := range workspaceRailRows {
		if id := workspaceRailID(home, item); id != "" && id == c.Page.Focus {
			c.railTop = min(max(c.railTop, i-height+1), i)
			break
		}
	}
	c.railTop = min(max(0, c.railTop), max(0, len(workspaceRailRows)-height))
	if spaced {
		rail.Blank()
	}
	for _, item := range workspaceRailRows[c.railTop:min(len(workspaceRailRows), c.railTop+height)] {
		switch item {
		case workspaceProfileHeading:
			heading := layout.Crop("   "+m.tr("customization.scope.profile"), width)
			text := lipgloss.NewStyle().Bold(true).Render(heading)
			rail.Lines = append(rail.Lines, theme.Render(text, theme.Accent, modalBackground, false))
		case workspaceGlobalDivider:
			rail.Lines = append(rail.Lines, theme.Render("  "+strings.Repeat("─", max(0, width-4)), theme.Divider, modalBackground, false))
		default:
			tile(item)
		}
		if spaced {
			rail.Blank()
		}
	}
	widget.ExtendHighlights(rail.Lines, highlights, modalBackground)
	return surface.PutBlock(x, y, rail)
}

func (m *Model) paintWorkspacePreview(surface widget.Surface, x, y, width, height int) []layout.Region {
	if height <= 0 {
		return nil
	}
	c := &m.profileDialogs.customization
	tabs := widget.Tabs{
		Selected: customizationPreviewPrefix + c.PreviewTab, PointerFocus: m.dialogPointer, Focused: c.Page.Focus, Hovered: m.hover,
		Variant: widget.LineTabs, Surface: modalBackground,
		Plain: m.lowColor(), Gap: 2,
	}
	if height <= 8 {
		tabs.Variant, tabs.Compact = widget.MinimalTabs, true
	}
	for _, tab := range customizationPreviewTabs {
		item := widget.Tab{ID: customizationPreviewPrefix + tab, Label: m.tr("customization.preview." + tab), Disabled: m.busy}
		if tab == "diagnostics" {
			if count := m.workspaceDiagnosticCount(); count > 0 {
				item.Count = strconv.Itoa(count)
			}
		}
		tabs.Items = append(tabs.Items, item)
	}
	block := tabs.Layout(width)
	if len(block.Lines)+1 >= height {
		tabs.Variant, tabs.Compact, tabs.Gap = widget.MinimalTabs, true, 1
		for i, tab := range customizationPreviewTabs {
			tabs.Items[i].Label = m.tr("customization.preview_short." + tab)
		}
		block = tabs.Layout(width)
	}
	block.Lines = block.Lines[:min(height, len(block.Lines))]
	block.Targets = slices.DeleteFunc(block.Targets, func(target layout.Region) bool { return target.Y >= height })
	hits := surface.PutBlock(x, y, block)
	y += len(block.Lines)
	if remaining := height - len(block.Lines); remaining > 0 {
		hits = append(hits, m.paintWorkspaceDocument(surface, x, y, width, remaining)...)
	}
	return hits
}

func (m *Model) paintOverrideScope(surface widget.Surface, x, y, width, height int) []layout.Region {
	c := &m.profileDialogs.customization
	global := c.Page.Name != "profile"
	_, present, enabled := c.currentOverride(global)
	if !present {
		// Keep the existing empty-state headings. The wide rail already
		// labels the local scope; leave a narrow title only when it fits.
		if !global && !m.customizationWide() && height > 1 {
			title := m.tr("customization.workspace.profile_yaml")
			surface.Put(x, y, theme.Render(layout.Crop(title, width), theme.Accent, modalBackground, false))
			y++
			height--
		}
		if height < 1 {
			return nil
		}
		if c.Page.Name == globalOverridePage && c.global == nil {
			// An unavailable snapshot isn't proof that the global YAML is empty.
			description := m.tr("customization.scope.global_description")
			surface.Put(x, y, theme.Render(layout.Crop(description, width), theme.Muted, modalBackground, false))
			return nil
		}
		hint := ""
		if global {
			hint = m.tr("customization.workspace.empty_global_hint")
		}
		paintCustomizationEmpty(surface, x, y, width, height, m.tr("customization.workspace.no_yaml"), hint)
		return nil
	}
	if !global && !c.RailVisible(m.customizationWide()) {
		title := m.tr("customization.workspace.local_title")
		status := theme.Render(m.localOverrideStatus(true, enabled), overrideStatusColor(enabled), modalBackground, false)
		surface.Put(x, y, layout.Pair(theme.Render(title, theme.Accent, modalBackground, false), status, width))
		y++
		height--
	}
	return m.paintWorkspaceDocument(surface, x, y, width, height)
}

func (m *Model) localOverrideStatus(present, enabled bool) string {
	if !present {
		return m.tr("customization.workspace.unset")
	}
	if !enabled {
		return m.tr("customization.disabled")
	}
	return m.tr("customization.workspace.configured")
}

func overrideStatusColor(enabled bool) string {
	if enabled {
		return theme.Success
	}
	return theme.Muted
}

func (m *Model) overridePreviewStatus(enabled bool) string {
	return theme.Render(m.customizationOverrideStatus(true, enabled), overrideStatusColor(enabled), modalBackground, false)
}

// Center one row above the middle of the document body, leaving the
// footer in its own position even in a short terminal.
func paintCustomizationEmpty(surface widget.Surface, x, y, width, height int, label, hint string) {
	if width <= 0 || height <= 0 {
		return
	}
	content := layout.Block{Lines: []string{theme.Render(layout.Crop(label, width), theme.Muted, modalBackground, false)}}
	if hint != "" {
		lines := strings.Split(layout.Wrap(hint, width), "\n")
		if len(lines) < height {
			for _, line := range lines {
				content.Lines = append(content.Lines, theme.Render(line, theme.Muted, modalBackground, false))
			}
		}
	}
	top := max(0, (height-len(content.Lines))/2-1)
	surface.PutBlock(x, y+top, layout.Center(content, width, len(content.Lines)))
}

func (m *Model) paintWorkspaceDocument(surface widget.Surface, x, y, width, height int) []layout.Region {
	if width < 6 || height <= 0 {
		return nil
	}
	c := &m.profileDialogs.customization
	v := m.workspaceInline()
	focus := c.Page.Focus == customDocument
	if c.inlineLimited && height > 1 {
		hint := "customization.workspace.preview_limit"
		if c.AggregatePreview(m.customizationWide()) {
			hint = "customization.workspace.config_preview_limit"
			if c.PreviewTab == "diff" {
				hint = "customization.workspace.diff_preview_limit"
			}
		}
		surface.Put(x, y+height-1, theme.Render(layout.Crop(m.tr(hint), width), theme.Muted, modalBackground, false))
		height--
	}
	v.SetSize(width-1, height)
	// A numbered YAML document already has a gutter divider. Preserve
	// the inset (and hit/scroll geometry) but not the duplicate rule.
	bg, marker, ink := theme.GridCardBackground, "│", theme.Border
	markerBackground := bg
	if focus {
		ink = theme.Focus
	}
	var document string
	if v.Lines != nil && !m.workspaceDiffShown() {
		marker, markerBackground = " ", v.Surface()
		document = v.YAMLView(focus)
	} else {
		document = v.View()
	}
	lines := strings.Split(document, "\n")
	for i, line := range lines[:min(len(lines), height)] {
		surface.Put(x, y+i, theme.Render(marker, ink, markerBackground, false)+theme.Render(layout.Pad(layout.Crop(line, width-1), width-1), theme.Foreground, bg, false))
	}
	if !m.busy {
		return []layout.Region{surface.Screen(layout.Region{ID: customDocument, X: x, Y: y, W: width, H: height})}
	}
	return nil
}

func (m *Model) workspaceInline() *document.Viewer {
	c := &m.profileDialogs.customization
	key := c.Page.Name + "/" + c.PreviewTab
	if c.AggregatePreview(m.customizationWide()) {
		key = "preview/" + c.PreviewTab
	}
	if m.workspaceDiffShown() {
		if c.fullDiff {
			key += "/all"
		} else {
			key += "/local"
		}
	}
	if c.inlineKey == key && !c.inlineStale {
		return &c.inline
	}
	preserveScroll := c.inlineKey == key
	x, y, width, height := c.inline.Viewport.XOffset(), c.inline.Viewport.YOffset(), c.inline.Viewport.Width(), c.inline.Viewport.Height()
	c.inlineKey, c.inlineStale = key, false
	c.inlineLimited = false
	title, raw, available := m.workspaceDocument()
	switch {
	case title == "diff":
		c.inline = m.workspaceDiffInline()
	case title == "diagnostics":
		text := m.customizationDiagnostics()
		if text == "" {
			text = m.tr("customization.workspace.no_diagnostics")
		}
		c.inline = plainWorkspaceViewport(strings.TrimSuffix(layout.CleanMultiline(text), "\n"))
	case available:
		c.inline = document.NewViewer(m.workspaceInlineText(string(raw)))
	default:
		c.inline = plainWorkspaceViewport(m.tr("customization.workspace.preview_unavailable"))
	}
	if preserveScroll {
		// Width excludes the gutter. Restore offsets before the next paint
		// clamps them to the actual pane size and possibly shorter content.
		c.inline.Viewport.SetWidth(width)
		c.inline.Viewport.SetHeight(height)
		c.inline.Viewport.SetXOffset(x)
		c.inline.Viewport.SetYOffset(y)
	}
	return &c.inline
}

func workspacePreviewLimited(bytes int) bool {
	return bytes > workspacePreviewByteLimit
}

func (m *Model) workspaceInlineText(text string) string {
	c := &m.profileDialogs.customization
	if workspacePreviewLimited(len(text)) {
		end := workspacePreviewByteLimit
		for end > 0 && !utf8.RuneStart(text[end]) {
			end--
		}
		text = text[:end]
		c.inlineLimited = true
	}
	return strings.TrimSuffix(layout.CleanMultiline(text), "\n")
}

func plainWorkspaceViewport(text string) document.Viewer {
	v := document.Viewer{Viewport: viewport.New()}
	v.Viewport.SetContent(text)
	return v
}
