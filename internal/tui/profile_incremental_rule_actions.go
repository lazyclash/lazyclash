package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

const incrementalRuleActionPrefix = "customization.rule."

func incrementalRuleActionID(action string, index int) string {
	return incrementalRuleActionPrefix + action + "." + strconv.Itoa(index)
}

func parseIncrementalRuleActionID(id string) (action string, index int, ok bool) {
	raw, found := strings.CutPrefix(id, incrementalRuleActionPrefix)
	if !found {
		return "", 0, false
	}
	action, rawIndex, found := strings.Cut(raw, ".")
	index, err := strconv.Atoi(rawIndex)
	return action, index, found && err == nil && index >= 0 && (action == "remove" || action == "relocate" || action == "restore")
}

func (c customizationEditor) incrementalRuleActionsVisible() bool {
	return c.Page.Name == "rules" && c.incremental.mode == incrementalFormMode && c.Draft.Token != ""
}

// Tab exposes the visible buttons of the current rule after the list itself.
// Arrow keys on the list still move by rule, not by button.
func (m *Model) incrementalRuleFocusOrder(ids []string) []string {
	c := &m.profileDialogs.customization
	if !c.incrementalRuleActionsVisible() {
		return ids
	}
	for _, hit := range m.targets {
		if _, index, ok := parseIncrementalRuleActionID(hit.ID); ok && index == c.Page.Selected {
			ids = append(ids, hit.ID)
		}
	}
	return ids
}

func (m *Model) applyIncrementalRuleAction(action string, index int) tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.incrementalRuleActionsVisible() || m.busy || m.quitting ||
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
	m.focusIncremental(customList)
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
