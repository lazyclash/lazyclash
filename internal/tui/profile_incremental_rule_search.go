package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/configsearch"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	incrementalFilterClear = incrementalFilter + ".clear"
	incrementalFilterCase  = incrementalFilter + ".case"
	incrementalFilterWord  = incrementalFilter + ".word"
	incrementalFilterRegex = incrementalFilter + ".regex"
)

func (m *Model) incrementalMatches() ([]int, error) {
	c := &m.profileDialogs.customization
	search := c.incremental.ruleSearch
	query := strings.TrimSpace(c.incremental.filter.Value())
	match, err := search.Matcher(query)
	if err != nil {
		return nil, err
	}
	var filtered []int
	if query == "" {
		total := len(c.Outbounds())
		if c.Page.Name == "rules" {
			total = len(c.Rules())
		}
		filtered = make([]int, total)
		for i := range filtered {
			filtered[i] = i
		}
		return filtered, nil
	}
	if c.Page.Name == "rules" {
		for i, row := range c.Rules() {
			kind, payload, target := mihomo.RuleFields(layout.Clean(row.Text))
			fields := configsearch.Row{Kind: kind, Value: payload, Target: target, Index: i}
			if fields.Matches(match) {
				filtered = append(filtered, i)
			}
		}
	} else {
		for i, row := range c.Outbounds() {
			kind, _ := row.Fields["type"].(string)
			fields := configsearch.Row{Kind: layout.Clean(kind), Value: layout.Clean(row.Name), Index: i}
			if fields.Matches(match) {
				filtered = append(filtered, i)
			}
		}
	}
	return filtered, nil
}

func (m *Model) incrementalFilterEdited() {
	c := &m.profileDialogs.customization
	c.Page.Top = 0
	if rows := m.filteredIncrementalRows(); len(rows) > 0 {
		c.Page.Selected = rows[0]
	}
}

func (m *Model) incrementalFilterClick(id string) (bool, tea.Cmd) {
	c := &m.profileDialogs.customization
	if !c.IncrementalPage() {
		return false, nil
	}
	e := &c.incremental
	if id == incrementalFilterClear {
		e.filter.Reset()
		id = incrementalFilter
	} else if !e.ruleSearch.Toggle(incrementalFilter, id) {
		return false, nil
	}
	m.failure = ""
	m.incrementalFilterEdited()
	return true, m.focusIncremental(id)
}

func (m *Model) incrementalSearchBar(width, count, total int, matchErr error) layout.Block {
	c := &m.profileDialogs.customization
	state := components.ControlState{
		PointerFocus: m.dialogPointer, Focus: c.Page.Focus, Hover: m.hover, Surface: modalBackground,
		Plain: m.buttonPlain(), Disabled: m.busy || m.quitting,
	}
	e := &c.incremental
	buttons := e.ruleSearch.Buttons(state, incrementalFilter)
	bar := components.SearchBar{
		CountWidth: 2 + components.SearchCountWidth(total), Surface: modalBackground, CountID: customList,
	}
	fieldWidth, _ := bar.SearchGeometry(width)
	components.ResizeInput(&e.filter, components.InputTextWidth(fieldWidth, components.MatchControlsWidth, true))
	field := state.SearchField(e.filter, incrementalFilter, incrementalFilterClear, fieldWidth, buttons, matchErr != nil)
	prefix := "  "
	if m.dialogPointer.Keyboard(c.Page.Focus) == customList {
		prefix = theme.Render(components.IconFocus+" ", theme.Focus, modalBackground, false)
	}
	countLabel := m.tr("rules.count", total)
	if strings.TrimSpace(e.filter.Value()) != "" {
		countLabel = m.tr("rules.filtered_count", count, total)
	}
	block := bar.Render(field, width, prefix+countLabel)
	if matchErr != nil {
		block.Lines = append(block.Lines, theme.Render(layout.Crop(m.tr("rules.invalid_regex"), width), theme.Error, modalBackground, false))
	}
	return block
}
