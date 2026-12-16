package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
)

func (c *customizationEditor) hasUnstagedYAML() bool {
	// A discard confirmation covers its editor without resolving the draft.
	return (c.IncrementalPage() || c.ParentIsEditor()) && c.incremental.mode == incrementalYAMLMode && c.incremental.yamlDirty
}

func (c *customizationEditor) incrementalYAMLSubmission() (app.ProfileCustomization, error) {
	return c.YAMLSubmission(c.Page.Name, c.incremental.yaml.Value(), c.incremental.yamlCRLF)
}

func (m *Model) setIncrementalMode(mode incrementalEditMode) tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if mode == incrementalYAMLMode {
		value, err := c.YAMLValue(c.Page.Name)
		if err != nil {
			m.failure = m.localizeError(err)
			return nil
		}
		// The textarea displays LF. Keep the original CRLF convention on
		// an edited document, just like the full subscription editor.
		e.yamlCRLF = strings.Contains(value, "\r\n") && strings.Count(value, "\r\n") == strings.Count(value, "\n")
		if e.yamlCRLF {
			value = strings.ReplaceAll(value, "\r\n", "\n")
		}
		e.yaml.SetValue(value)
		if e.yaml.Value() != value {
			m.failure = m.incrementalLabel("yaml_load_error")
			return nil
		}
		e.yaml.MoveToBegin()
		e.yamlOriginal = value
	}
	e.mode, e.picking, e.scroll = mode, false, 0
	e.blockedDelete = nil
	e.yamlDirty, e.yamlZoomed = false, false
	m.failure = ""
	return m.focusIncremental(m.incrementalBodyControls()[0])
}

func (m *Model) leaveIncrementalYAML() tea.Cmd {
	c := &m.profileDialogs.customization
	e := &c.incremental
	if !e.yamlDirty {
		return m.setIncrementalMode(incrementalFormMode)
	}
	draft, err := c.incrementalYAMLSubmission()
	if err != nil {
		m.failure = m.localizeError(err)
		return m.focusIncremental(incrementalYAMLText)
	}
	e.returnToVisual = true
	return m.previewCustomization(draft)
}
