package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
)

func (c *customizationEditor) rowActions() overrides.RowActions {
	if c.incremental.mode != incrementalFormMode || c.Draft.Token == "" {
		return ""
	}
	switch c.Page.Name {
	case "rules":
		return overrides.RuleActions
	case "proxies", "groups":
		return overrides.OutboundActions
	}
	return ""
}

func (m *Model) applyIncrementalRuleAction(action string, index int) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.rowActions() != overrides.RuleActions || m.busy || m.quitting ||
		index < 0 || index >= len(c.Rules()) || !slices.Contains(m.filteredIncrementalRows(), index) {
		return nil
	}
	rule := c.Rules()[index]
	switch action {
	case "relocate":
		if rule.Removed || rule.Source != mihomo.EditSourceCustom || rule.Position != mihomo.RulePrepend && rule.Position != mihomo.RuleAppend {
			return nil
		}
	case "remove":
		if rule.Removed {
			return nil
		}
	case "restore":
		if !rule.Removed {
			return nil
		}
	default:
		return nil
	}
	c.Rule = rule
	c.Page.Selected = index
	m.hover, m.failure = "", ""
	m.focusIncremental(overrides.ListID)
	cmd := m.editCustomizationRules(action, nil)
	if cmd != nil && action == "relocate" {
		c.incremental.addCount = 1
		c.incremental.addPrepend = rule.Position == mihomo.RuleAppend
	}
	if cmd != nil && action == "remove" && rule.Source == mihomo.EditSourceCustom && index == len(c.Rules())-1 {
		c.Page.Selected = max(0, index-1)
	}
	return cmd
}

func (m *Model) applyIncrementalOutboundAction(action string, index int) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.rowActions() != overrides.OutboundActions || m.busy || m.quitting || index < 0 || index >= len(c.Outbounds()) {
		return nil
	}
	filtered := m.filteredIncrementalRows()
	at := slices.Index(filtered, index)
	if at < 0 {
		return nil
	}
	row := c.Outbounds()[index]
	if row.Removed != (action == "restore") || action == "relocate" && row.Source != mihomo.EditSourceCustom {
		return nil
	}
	c.Page.Selected = index
	m.hover, m.failure = "", ""
	c.incremental.blockedDelete = nil
	if action == "remove" {
		if refs := c.Draft.View.ReferencesToOutbound(row.Name); len(refs) != 0 {
			c.incremental.blockedDelete = &incrementalDeleteBlock{name: row.Name, refs: refs}
			return m.focusIncremental(incrementalReferences)
		}
	}
	m.focusIncremental(overrides.ListID)
	target := row.Name
	if action == "remove" && row.Source == mihomo.EditSourceCustom {
		switch {
		case at+1 < len(filtered):
			target = c.Outbounds()[filtered[at+1]].Name
		case at > 0:
			target = c.Outbounds()[filtered[at-1]].Name
		default:
			target = ""
		}
	}
	edits, changed := c.ChangeOutbound(c.Category(), action, row.Name)
	if !changed {
		return nil
	}
	cmd := m.updateCustomizationEdits(edits)
	if cmd != nil {
		c.incremental.outboundSelection = target
	}
	return cmd
}
