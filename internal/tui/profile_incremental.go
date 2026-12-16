package tui

import (
	"image"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

const (
	incrementalFormTab     = "customization.editor.form-tab"
	incrementalYAMLTab     = "customization.editor.yaml-tab"
	incrementalRuleType    = "customization.editor.rule-type"
	incrementalRuleContent = "customization.editor.rule-content"
	incrementalPolicy      = "customization.editor.policy"
	incrementalLinks       = "customization.editor.links"
	incrementalGroupType   = "customization.editor.group-type"
	incrementalGroupName   = "customization.editor.group-name"
	incrementalMembers     = "customization.editor.members"
	incrementalMemberQuery = "customization.editor.member-query"
	incrementalMemberRows  = "customization.editor.member-rows"
	incrementalMemberDone  = "customization.editor.member-done"
	incrementalFilter      = "customization.editor.filter"
	incrementalPrepend     = "customization.editor.prepend"
	incrementalAppend      = "customization.editor.append"
	incrementalYAMLText    = "customization.editor.yaml"
)

const incrementalMemberPrefix = "customization.editor.member."

type incrementalEditMode uint8

const (
	incrementalFormMode incrementalEditMode = iota + 1
	incrementalYAMLMode
)

type incrementalEditor struct {
	profilepage.OverrideForm
	template, pendingTemplate                *incrementalTemplate
	rule, name, filter, memberFilter         textinput.Model
	links                                    textarea.Model
	yaml                                     yamlEditor
	ruleSearch                               components.MatchOptions
	mode                                     incrementalEditMode
	returnToVisual                           bool
	yamlOriginal                             string
	yamlDirty, yamlZoomed, yamlCRLF, picking bool
	areaOrigin                               image.Point
	memberIndex, memberTop                   int
	scroll, scrollMax, pageSize              int
	followFocus                              bool
	addCount                                 int
	addPrepend                               bool
	outboundSelection                        string
	blockedDelete                            *incrementalDeleteBlock
}

// Rule and group forms retain their values after a successful addition. Link
// input is cleared on success, so it never needs a second copy here.
type incrementalTemplate struct {
	profilepage.OverrideForm
	rule, name string
}

func (e *incrementalEditor) hasUnaddedInput() bool {
	if e.links.Value() != "" {
		return true
	}
	rule, name := e.rule.Value(), e.name.Value()
	if rule == "" && name == "" && len(e.Members) == 0 {
		return false
	}
	t := e.template
	return t == nil || t.rule != rule || t.name != name || t.RuleType != e.RuleType ||
		t.Target != e.Target || t.GroupType != e.GroupType || !slices.Equal(t.Members, e.Members)
}

func (c *customizationEditor) incrementalChanged() bool {
	return c.EditorChanged(c.hasUnstagedYAML()) || c.incremental.hasUnaddedInput()
}

func (m *Model) closeIncrementalEditor() {
	c := &m.profileDialogs.customization
	if c.FinishEditor(false) {
		c.incremental = incrementalEditor{}
		m.failure, m.message = "", ""
		return
	}
	m.closeCustomization()
}

func (m *Model) beginIncrementalEditor() tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.IncrementalPage() {
		return nil
	}
	input := func(placeholder string) textinput.Model {
		v := components.NewSearchInput(placeholder, 0, modalBackground)
		v.Prompt = ""
		v.SetVirtualCursor(true)
		return v
	}
	c.incremental = incrementalEditor{
		rule: input("example.com"), name: input(""), filter: input(m.incrementalLabel("filter_hint")),
		memberFilter: input(m.incrementalLabel("filter_hint")),
		OverrideForm: profilepage.NewOverrideForm(),
		links:        *newAccessTextarea("", "socks5://host:1080#Name", 3),
		yaml:         newYAMLEditor(""),
		mode:         incrementalFormMode,
	}
	c.incremental.filter.Placeholder = m.incrementalLabel("outbound_filter_hint")
	if c.Page.Name == "rules" {
		c.incremental.filter.Placeholder = m.tr("rules.search_placeholder")
	}
	c.incremental.filter.SetVirtualCursor(false)
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) incrementalLabel(key string, args ...any) string {
	return m.tr("customization.editor."+key, args...)
}

func (m *Model) incrementalBodyControls() []string {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.mode == incrementalYAMLMode {
		return []string{incrementalYAMLText}
	}
	var ids []string
	switch c.Page.Name {
	case "rules":
		ids = []string{incrementalRuleType, incrementalRuleContent, incrementalPolicy}
	case "proxies":
		ids = []string{incrementalLinks}
	case "groups":
		ids = []string{incrementalGroupType, incrementalGroupName, incrementalMembers}
		if e.picking {
			return append(ids, incrementalMemberQuery, incrementalMemberRows, incrementalMemberDone, incrementalFilter, customList)
		}
	}
	if m.canAddIncremental() {
		ids = append(ids, incrementalPrepend, incrementalAppend)
	}
	return append(ids, incrementalFilter, customList)
}

func (m *Model) incrementalFocusOrder() []string {
	c := &m.profileDialogs.customization
	ids := []string{incrementalFormTab, incrementalYAMLTab}
	for _, id := range m.incrementalBodyControls() {
		ids = append(ids, id)
		if id == incrementalFilter {
			if c.incremental.filter.Value() != "" {
				ids = append(ids, incrementalFilterClear)
			}
			ids = append(ids, incrementalFilterCase, incrementalFilterWord, incrementalFilterRegex)
		}
	}
	ids = m.incrementalRuleFocusOrder(ids)
	ids = m.incrementalOutboundFocusOrder(ids)
	if c.incremental.mode == incrementalYAMLMode {
		ids = m.appendYAMLToolFocus(ids)
	}
	for _, button := range m.incrementalFooterButtons() {
		if !button.Options.Disabled {
			ids = append(ids, button.ID)
		}
	}
	return ids
}

func (e *incrementalEditor) input(id string) *textinput.Model {
	switch id {
	case incrementalRuleContent:
		return &e.rule
	case incrementalGroupName:
		return &e.name
	case incrementalFilter:
		return &e.filter
	case incrementalMemberQuery:
		return &e.memberFilter
	}
	return nil
}

func (e *incrementalEditor) area(id string) *textarea.Model {
	switch id {
	case incrementalLinks:
		return &e.links
	case incrementalYAMLText:
		return e.yaml.Model
	}
	return nil
}

func (m *Model) focusIncremental(id string) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if previous := e.input(c.Page.Focus); previous != nil {
		previous.Blur()
	}
	if previous := e.area(c.Page.Focus); previous != nil {
		m.endProfileTextareaSelection()
		previous.Blur()
	}
	c.Page.Focus = id
	e.followFocus = true
	if next := e.input(id); next != nil {
		return next.Focus()
	}
	if next := e.area(id); next != nil {
		return next.Focus()
	}
	return nil
}

func (m *Model) incrementalTextInput(msg tea.Msg) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if m.busy || m.quitting {
		return nil
	}
	if paste, ok := msg.(tea.PasteMsg); ok && len(paste.Content) > profilepage.OverridePasteLimit {
		m.failure = m.incrementalLabel("paste_limit")
		return nil
	}
	var cmd tea.Cmd
	if input := e.input(c.Page.Focus); input != nil {
		var changed bool
		changed, cmd = updateProfileText(input, msg)
		if changed {
			m.failure = ""
			switch c.Page.Focus {
			case incrementalFilter:
				m.incrementalFilterEdited()
			case incrementalMemberQuery:
				e.memberTop, e.memberIndex = 0, 0
			}
		}
	}
	if area := e.area(c.Page.Focus); area != nil {
		before := area.Value()
		if c.Page.Focus == incrementalYAMLText {
			var failure string
			cmd, failure = e.yaml.update(msg, before)
			if failure != "" {
				m.failure = m.tr(failure)
				return nil
			}
		} else {
			*area, cmd = area.Update(msg)
		}
		if value := area.Value(); value != before {
			m.failure = ""
			if c.Page.Focus == incrementalYAMLText {
				e.yamlDirty = value != e.yamlOriginal
			}
		}
	}
	return cmd
}

func (m *Model) filteredIncrementalRows() []int {
	rows, _ := m.incrementalMatches()
	return rows
}

func (c *customizationEditor) incrementalCandidates() []string {
	return c.MemberCandidates(c.incremental.name.Value(), c.incremental.memberFilter.Value())
}

// The picker is a single Tab stop, but only a painted member row is actionable.
func (c *customizationEditor) incrementalFocusTarget() string {
	if c.Page.Focus != incrementalMemberRows {
		return c.Page.Focus
	}
	names := c.incrementalCandidates()
	if i := c.incremental.memberIndex; i >= 0 && i < len(names) {
		return incrementalMemberPrefix + names[i]
	}
	return ""
}

func (c *customizationEditor) incrementalChoice(id string) (*string, []string) {
	e := &c.incremental
	if e.mode != incrementalFormMode {
		return nil, nil
	}
	switch {
	case c.Page.Name == "rules" && id == incrementalRuleType:
		return &e.RuleType, profilepage.OverrideRuleTypes()
	case c.Page.Name == "rules" && id == incrementalPolicy:
		return &e.Target, c.Draft.View.GroupMemberNames
	case c.Page.Name == "groups" && id == incrementalGroupType:
		return &e.GroupType, profilepage.OverrideGroupTypes()
	}
	return nil, nil
}

func (m *Model) ownsIncrementalMenu() bool {
	switch m.menu.Anchor().ID {
	case incrementalRuleType, incrementalPolicy, incrementalGroupType:
		return true
	}
	return false
}

func (m *Model) openIncrementalMenu(id, value string, choices []string) {
	if len(choices) == 0 {
		return
	}
	m.focusIncremental(id)
	m.hover = ""
	m.layout()
	for _, target := range m.targets {
		if target.ID != id {
			continue
		}
		items := make([]components.MenuItem, 0, len(choices))
		for _, choice := range choices {
			items = append(items, components.MenuItem{ID: choice, Label: choice})
		}
		selector := components.Select{Items: items, Value: value, Layout: components.SelectField}
		selector.Show(&m.menu, target)
		return
	}
}

func (m *Model) applyIncrementalChoice(result components.MenuResult) {
	if !result.Closed {
		return
	}
	m.hover = ""
	if result.Action != "" && m.form == customizationForm && !m.busy && !m.quitting {
		value, choices := m.profileDialogs.customization.incrementalChoice(m.menu.Anchor().ID)
		if value != nil && slices.Contains(choices, result.Action) {
			*value = result.Action
		}
	}
}

func (m *Model) incrementalKey(key tea.KeyPressMsg) (bool, tea.Cmd) {
	if strings.HasPrefix(m.hover, incrementalMemberPrefix) {
		m.hover = ""
	}
	c := &m.profileDialogs.customization
	e := &c.incremental
	focus := c.Page.Focus
	name := key.String()
	switch name {
	case "left", "right":
		step := 1
		if name == "left" {
			step = -1
		}
		if next := m.incrementalModeTabs().NextFocus(step); next != "" {
			return true, m.focusIncremental(next)
		}
	case "esc":
		return true, m.customizationBack()
	case "tab", "shift+tab":
		ids := m.incrementalFocusOrder()
		if next := components.NextFocus(ids, focus, name == "shift+tab"); next != "" {
			return true, m.focusIncremental(next)
		}
		return true, nil
	case "ctrl+s":
		if e.mode == incrementalYAMLMode {
			if key.IsRepeat {
				return true, nil
			}
			return true, m.saveCustomization()
		}
	}
	if e.input(focus) != nil {
		if name == "enter" {
			if key.IsRepeat || !m.targetVisible(focus) {
				e.followFocus = true
				return true, nil
			}
			if focus == incrementalFilter {
				return true, m.focusIncremental(customList)
			}
			return m.incrementalKey(tea.KeyPressMsg{Code: tea.KeyTab})
		}
		if name != "esc" {
			return true, m.incrementalTextInput(key)
		}
	}
	if e.area(focus) != nil && name != "esc" && (focus == incrementalYAMLText || name != "pgup" && name != "pgdown") {
		return true, m.incrementalTextInput(key)
	}
	switch name {
	case "up", "down", "pgup", "pgdown", "home", "end":
		delta := 1
		if name == "up" || name == "pgup" || name == "home" {
			delta = -1
		}
		if name == "up" || name == "down" {
			if value, choices := c.incrementalChoice(focus); value != nil {
				if key.IsRepeat || !m.targetVisible(focus) {
					e.followFocus = true
					return true, nil
				}
				m.openIncrementalMenu(focus, *value, choices)
				return true, nil
			}
		}
		if focus == customList || focus == incrementalMemberRows {
			m.moveIncrementalSelection(name, delta)
			return true, nil
		}
		if name == "pgup" || name == "pgdown" {
			m.scrollIncremental(delta * max(1, e.pageSize-1))
			return true, nil
		}
	case "enter", "space", " ":
		if key.IsRepeat || focus == customList {
			return true, nil
		}
		target := c.incrementalFocusTarget()
		if target == "" || !m.targetVisible(target) {
			e.followFocus = true
			return true, nil
		}
		return true, m.customizationClick(target)
	case "/":
		if e.mode == incrementalYAMLMode {
			return true, nil
		}
		return true, m.focusIncremental(incrementalFilter)
	}
	return false, nil
}

func (m *Model) moveIncrementalSelection(key string, delta int) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if key == "pgup" || key == "pgdown" {
		delta *= 5
	}
	move := func(index, count int) int {
		switch key {
		case "home":
			return 0
		case "end":
			return count - 1
		}
		return min(max(0, index+delta), count-1)
	}
	if c.Page.Focus == incrementalMemberRows {
		m.hover = ""
		if count := len(c.incrementalCandidates()); count > 0 {
			e.memberIndex = move(e.memberIndex, count)
		}
	} else if rows := m.filteredIncrementalRows(); len(rows) > 0 {
		c.Page.Selected = rows[move(slices.Index(rows, c.Page.Selected), len(rows))]
	}
	e.followFocus = true
}

func (m *Model) scrollIncremental(delta int) {
	e := &m.profileDialogs.customization.incremental
	e.followFocus = false
	e.scroll = min(max(0, e.scroll+delta), e.scrollMax)
}

func (m *Model) incrementalClick(id string) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if !c.IncrementalPage() {
		return false, nil
	}
	if isYAMLTool(id) {
		if m.busy || m.quitting || e.mode != incrementalYAMLMode || c.Draft.Token == "" || !m.targetVisible(id) {
			return true, nil
		}
		switch id {
		case yamlToolZoom:
			e.yamlZoomed = !e.yamlZoomed
			m.hover = ""
			if !e.yamlZoomed && !m.incrementalYAMLCanZoom() && c.Page.Focus == id {
				return true, m.focusIncremental(incrementalYAMLText)
			}
		case yamlToolPaste:
			focus := m.focusIncremental(incrementalYAMLText)
			return true, tea.Batch(focus, m.requestYAMLClipboard(&e.yaml))
		case yamlToolFormat:
			if m.formatEditableYAML(&e.yaml) {
				e.yamlDirty = e.yaml.Value() != e.yamlOriginal
			}
		}
		return true, nil
	}
	if action, index, ok := parseIncrementalRuleActionID(id); ok {
		return true, m.applyIncrementalRuleAction(action, index)
	}
	if action, index, ok := parseIncrementalOutboundActionID(id); ok {
		return true, m.applyIncrementalOutboundAction(action, index)
	}
	if handled, cmd := m.incrementalFilterClick(id); handled {
		return true, cmd
	}
	if name, ok := strings.CutPrefix(id, incrementalMemberPrefix); ok && e.picking {
		if names := c.incrementalCandidates(); slices.Contains(names, name) {
			e.memberIndex = slices.Index(names, name)
			e.ToggleMember(name)
			return true, m.focusIncremental(incrementalMemberRows)
		}
	}
	if e.input(id) != nil || e.area(id) != nil {
		return true, m.focusIncremental(id)
	}
	if value, choices := c.incrementalChoice(id); value != nil {
		m.openIncrementalMenu(id, *value, choices)
		return true, nil
	}
	switch id {
	case customList:
		return true, m.focusIncremental(customList)
	case incrementalFormTab:
		if e.mode == incrementalYAMLMode {
			return true, m.leaveIncrementalYAML()
		}
		return true, m.focusIncremental(id)
	case incrementalYAMLTab:
		if e.mode == incrementalFormMode {
			return true, m.setIncrementalMode(incrementalYAMLMode)
		}
		return true, m.focusIncremental(id)
	case incrementalMembers:
		e.picking = !e.picking
		e.memberIndex, e.memberTop = 0, 0
		e.memberFilter.Reset()
		if e.picking {
			return true, m.focusIncremental(incrementalMemberQuery)
		}
		return true, m.focusIncremental(incrementalMembers)
	case incrementalMemberDone:
		e.picking = false
		return true, m.focusIncremental(incrementalMembers)
	case incrementalPrepend, incrementalAppend:
		return true, m.addIncremental(id == incrementalPrepend)
	}
	return false, nil
}

func (m *Model) incrementalAdditionInput() (id, value string) {
	if m.form != customizationForm || m.busy || m.quitting || m.menu.IsOpen() && m.ownsIncrementalMenu() {
		return "", ""
	}
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.mode != incrementalFormMode || e.picking {
		return "", ""
	}
	switch c.Page.Name {
	case "rules":
		return incrementalRuleContent, e.rule.Value()
	case "proxies":
		return incrementalLinks, e.links.Value()
	case "groups":
		return incrementalGroupName, e.name.Value()
	}
	return "", ""
}

func (m *Model) canAddIncremental() bool {
	id, value := m.incrementalAdditionInput()
	c := &m.profileDialogs.customization
	return id != "" && c.CanAdd(c.incremental.OverrideForm, value)
}

func (m *Model) addIncremental(prepend bool) tea.Cmd {
	field, value := m.incrementalAdditionInput()
	if field == "" {
		return nil
	}
	c := &m.profileDialogs.customization
	e := &c.incremental
	addition, err := c.PrepareAddition(e.OverrideForm, value, prepend)
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(field)
	}
	if addition.Count == 0 {
		return nil
	}
	id := incrementalAppend
	if prepend {
		id = incrementalPrepend
	}
	m.focusIncremental(id)
	m.failure = ""
	cmd := m.updateCustomizationEdits(addition.Edits)
	if cmd != nil {
		e.addCount, e.addPrepend, e.outboundSelection = addition.Count, prepend, addition.FirstName
		if c.Page.Name != "proxies" {
			e.pendingTemplate = &incrementalTemplate{OverrideForm: e.OverrideForm, rule: e.rule.Value(), name: e.name.Value()}
			e.pendingTemplate.Members = slices.Clone(e.Members)
		}
	}
	return cmd
}

func (m *Model) finishIncrementalAdd() tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if e.pendingTemplate != nil {
		e.template, e.pendingTemplate = e.pendingTemplate, nil
	}
	if target := e.outboundSelection; target != "" {
		e.outboundSelection = ""
		if i := slices.IndexFunc(c.Outbounds(), func(row mihomo.OutboundRow) bool { return row.Name == target }); i >= 0 {
			c.Page.Selected = i
			if e.addCount > 0 {
				c.Page.Top = i
			}
		}
	}
	if e.addCount == 0 {
		return nil
	}
	if c.Page.Name == "rules" {
		row := 0
		if !e.addPrepend {
			row = max(0, len(c.Rules())-e.addCount)
		}
		c.Page.Selected, c.Page.Top = row, row
	} else if c.Page.Name == "proxies" {
		e.links.Reset()
	}
	e.addCount = 0
	return m.focusIncremental(customList)
}
