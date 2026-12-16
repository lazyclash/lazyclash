package tui

import (
	"bytes"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"gopkg.in/yaml.v3"

	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

func (m *Model) openCustomizationInput(operation, value, placeholder string) tea.Cmd {
	c := &m.profileDialogs.customization
	c.Open("input", customText)
	c.Operation = operation
	c.text = *newAccessTextarea(cleanMultiline(value), placeholder, 4)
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
			if strings.IndexFunc(rule, unicode.IsControl) >= 0 {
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
		values, err := profilepage.ParseOutboundInput(text, field)
		if err != nil {
			m.failure = m.tr("customization.outbound_input_error")
			return nil
		}
		return m.addCustomizationOutbounds(values, false)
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

func (m *Model) addCustomizationOutbounds(values []map[string]any, prepend bool) tea.Cmd {
	c := &m.profileDialogs.customization
	edits, selection, err := c.AddOutbounds(c.Category(), values, prepend)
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

func yamlDocument(value any) string {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimSuffix(buf.String(), "\n")
}
