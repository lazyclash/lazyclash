package tui

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// Bubbles reports the visible cell position, including horizontal scrolling.
func searchCursorColumn(input textinput.Model) (int, bool) {
	if cursor := input.Cursor(); cursor != nil {
		return cursor.X, true
	}
	return 0, false
}

// activeInputField follows the same modal priority as renderLayout. An input
// behind another surface cannot claim the terminal cursor.
func (m *Model) activeInputField() (*textinput.Model, string, bool) {
	if m.busy || m.quitting {
		return nil, "", false
	}
	layer := m.inputLayer()
	if m.hiddenDialog(layer) {
		return nil, "", false
	}
	switch layer {
	case layerMenu:
		input, field, ok := m.menu.SearchField()
		return input, field.ID, ok
	case layerNetwork:
		if m.network.Step == "edit" && !m.network.Access.BindMenu.Open {
			if input := m.network.Field(m.network.Focus); input != nil {
				return input, m.network.Focus, true
			}
		}
		return nil, "", false
	case layerNumber:
		return &m.settings.Number.Input, m.settings.Number.ID, true
	case layerWizard:
		if input := m.wizardInput(); input != nil {
			return input, m.wizard.Focus, true
		}
		return nil, "", false
	case layerProviders:
		input, editing := m.providers.Input()
		return input, "providers.search", editing && m.focus == "providers.search"
	case layerForm:
		return m.activeFormInput()
	case layerPage:
	default:
		return nil, "", false
	}
	if m.inlineInputActive() {
		return m.inlineField(m.focus), m.focus, true
	}
	switch m.page {
	case "proxies":
		return &m.proxies.Search, "proxies.search", m.proxies.Editing && m.focus == "proxies.search"
	case "profiles":
		return &m.profilesUI.URL, "profiles.url", m.profilesUI.Editing && m.focus == "profiles.url"
	case "connections":
		return &m.connections.Search, "conn.search", m.connections.Editing && m.focus == "conn.search"
	case "rules":
		return &m.rules.Search, "rules.search", m.rules.Editing && m.focus == "rules.search"
	case "logs":
		return m.logs.Input(), "logs.search", m.logs.Editing() && m.focus == "logs.search"
	}
	return nil, "", false
}

func (m *Model) activeFormInput() (*textinput.Model, string, bool) {
	if m.form == "website-editor" {
		if input := m.websiteEditorInput(); input != nil {
			return input, m.focus, true
		}
		return nil, "", false
	}
	if m.form == clientPreferenceForm {
		if input := m.textFormInput(m.inputFocus); input != nil {
			return input, m.inputFocus, input.Focused()
		}
		return nil, "", false
	}
	if m.form == "runtime-config" {
		input := &m.profileDialogs.runtimeConfig.Input
		return input, document.SearchID, input.Focused()
	}
	if c := &m.profileDialogs.customization; m.form == customizationForm && c.IncrementalPage() {
		input := c.Editor.Input(c.Page.Focus)
		return input, c.Page.Focus, input != nil && input.Focused()
	}
	if m.profileFieldsForm() {
		if input := m.profileCreateActive(); input != nil && input.Focused() {
			return input, profileCreateFieldID(m.profileDialogs.fields.field), true
		}
	} else if m.form != "tun-confirm" && m.form != lingerForm && m.form != iconPreviewForm && m.form != terminalForm && m.form != "website-list" && m.input.Focused() {
		return &m.input, "import-input", true
	}
	return nil, "", false
}

// The menu owns its search region separately from the underlying page.
func (m *Model) visibleInput() (*textinput.Model, layout.Region) {
	input, id, editing := m.activeInputField()
	if editing {
		if _, search, ok := m.menu.SearchField(); ok {
			return input, search
		}
		for _, field := range m.targets {
			if field.ID == id && field.InputWidth > 0 && (field.H == 1 || field.H == 3) {
				return input, field
			}
		}
	}
	return nil, layout.Region{}
}

func (m *Model) inputCursor() *tea.Cursor {
	input, field := m.visibleInput()
	if input == nil {
		return nil
	}
	prepared := widget.PrepareInput(*input, field.InputWidth, theme.Background, false)
	prepared.Focus()
	cursor := prepared.Cursor()
	if cursor == nil || cursor.X > field.InputWidth {
		return nil
	}
	origin := field.InputOrigin()
	cursor.X, cursor.Y = origin.X+cursor.X, origin.Y
	if cursor.X < 0 || cursor.X >= m.width || cursor.Y < 0 || cursor.Y >= m.height ||
		layout.Overlap(m.tooltip.bounds, layout.Region{X: cursor.X, Y: cursor.Y, W: 1, H: 1}) {
		return nil
	}
	return cursor
}
