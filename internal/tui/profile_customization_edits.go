package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) openCustomizationInput(operation, placeholder string) tea.Cmd {
	c := &m.profileDialogs.customization
	c.Open("input", customText)
	c.Operation = operation
	c.text = *widget.NewTextarea("", placeholder, 4)
	m.failure = ""
	return c.text.Focus()
}

func (m *Model) customizationTextInput(msg tea.Msg) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.IncrementalPage() {
		return m.incrementalTextInput(msg)
	}
	if c.Page.Name != "input" || c.Page.Focus != customText || m.busy || m.quitting {
		return nil
	}
	previous := c.text.Value()
	var cmd tea.Cmd
	c.text, cmd = c.text.Update(msg)
	if previous != c.text.Value() {
		m.failure = ""
	}
	return cmd
}

func (m *Model) submitCustomizationText() tea.Cmd {
	c := &m.profileDialogs.customization
	text := c.text.Value()
	switch c.Operation {
	case "prepend", "append":
		rows := textLines(text)
		if len(rows) == 0 {
			m.failure = m.tr("customization.rule_input_error")
			return nil
		}
		for _, rule := range rows {
			if !mihomo.ValidEditLine(rule) {
				m.failure = m.tr("customization.rule_input_error")
				return nil
			}
		}
		return m.editCustomizationRules(c.Operation, rows)
	case "add-outbound":
		field := "proxies"
		if c.Category() == "groups" {
			field = "proxy-groups"
		}
		values, err := mihomo.ParseOutboundInput(text, field)
		if err != nil {
			m.failure = m.tr("customization.outbound_input_error")
			return nil
		}
		return m.appendCustomizationOutbounds(values)
	}
	return nil
}

func textLines(text string) []string {
	var rows []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			rows = append(rows, line)
		}
	}
	return rows
}

func (m *Model) editCustomizationRules(operation string, values []string) tea.Cmd {
	c := &m.profileDialogs.customization
	edits, changed := c.EditRules(operation, c.Rule, values)
	if !changed {
		return nil
	}
	return m.updateCustomizationEdits(edits)
}

func (m *Model) appendCustomizationOutbounds(values []map[string]any) tea.Cmd {
	c := &m.profileDialogs.customization
	edits, selection, err := c.AddOutbounds(c.Category(), values, false)
	if err != nil {
		m.failure = m.localizeError(err)
		return nil
	}
	if selection == "" {
		return nil
	}
	cmd := m.updateCustomizationEdits(edits)
	if cmd != nil {
		c.incremental.outboundSelection = selection
	}
	return cmd
}
