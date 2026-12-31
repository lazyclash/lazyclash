package tui

import (
	"image"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/document"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles/overrides"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func (m *Model) inputTextarea(id string) *textarea.Model {
	if id == "" {
		return nil
	}
	if m.network.Open {
		if m.network.Step != "edit" || m.network.Access.BindMenu.Open {
			return nil
		}
		if editor := m.profileYAMLEditor(id); editor != nil {
			return editor.Model
		}
		return m.network.Textarea(id)
	}
	if id == customText && m.form == customizationForm && m.profileDialogs.customization.Page.Name == "input" {
		return &m.profileDialogs.customization.Text
	}
	if editor := m.profileYAMLEditor(id); editor != nil {
		return editor.Model
	}
	if m.profileDialogs.customization.Widgets == nil {
		return nil
	}
	return m.profileDialogs.customization.Editor.Area(id)
}

func (m *Model) profileYAMLEditor(id string) *document.Editor {
	switch id {
	case network.DNSYAMLID, network.TUNYAMLID:
		if p := &m.network; p.Open {
			editor, _ := p.YAMLInput(id).(*document.Editor)
			return editor
		}
	case profileEditorText:
		if editor := m.profileDialogs.editor.inline; editor != nil && editor.area != nil {
			return editor.area
		}
	case overrides.YAMLTextID:
		if m.profileDialogs.customization.Widgets == nil {
			return nil
		}
		if editor := &m.profileDialogs.customization.Editor.YAML; editor.Model != nil {
			return editor
		}
	}
	return nil
}

func (m *Model) textareaOrigin(hit layout.Region) image.Point {
	if hit.ID == network.DNSYAMLID || hit.ID == network.TUNYAMLID || hit.ID == profileEditorText {
		return image.Pt(hit.X+document.TextareaInset, hit.Y)
	}
	if m.network.Open {
		return hit.InputOrigin()
	}
	if hit.ID == customText {
		if hit.H < 3 {
			return image.Pt(hit.X, hit.Y)
		}
		return image.Pt(hit.X+2, hit.Y+1)
	}
	return m.profileDialogs.customization.Editor.AreaOrigin
}

func (m *Model) endTextareaDrag() {
	if editor := m.profileYAMLEditor(m.textareaDrag); editor != nil {
		editor.EndSelection()
	} else if area := m.inputTextarea(m.textareaDrag); area != nil {
		area.EndSelection()
	}
	m.textareaDrag = ""
}

func (m *Model) textareaMouse(event tea.MouseMsg) (bool, tea.Cmd) {
	if m.busy || m.quitting {
		return false, nil
	}
	mouse := event.Mouse()
	switch event.(type) {
	case tea.MouseClickMsg:
		m.endTextareaDrag()
		if mouse.Button != tea.MouseLeft || m.notification.Covers(mouse.X, mouse.Y) {
			return false, nil
		}
		for _, hit := range m.targets {
			if mouse.X < hit.X || mouse.X >= hit.X+hit.W || mouse.Y < hit.Y || mouse.Y >= hit.Y+hit.H {
				continue
			}
			if area := m.inputTextarea(hit.ID); area != nil {
				var cmd tea.Cmd
				switch {
				case m.network.Open:
					cmd = m.networkMouse(event)
					m.network.Reveal = false
				case hit.ID == customText:
					cmd = m.customizationClick(hit.ID)
				case hit.ID == profileEditorText:
					cmd = m.focusInlineProfileEditor(hit.ID)
				default:
					cmd = m.focusIncremental(hit.ID)
					// Keep the clicked row under the pointer if the body was scrolled.
					m.profileDialogs.customization.Editor.FollowFocus = false
				}
				m.textareaDrag = hit.ID
				m.hover = hit.ID
				origin := m.textareaOrigin(hit)
				x, y := mouse.X-origin.X, min(max(mouse.Y-origin.Y, 0), area.Height()-1)
				if editor := m.profileYAMLEditor(hit.ID); editor != nil {
					editor.BeginSelection(x, y)
				} else {
					area.BeginSelection(x, y)
				}
				return true, cmd
			}
		}
	case tea.MouseMotionMsg, tea.MouseReleaseMsg:
		if m.textareaDrag == "" {
			return false, nil
		}
		if mouse.Button == tea.MouseLeft {
			for _, hit := range m.targets {
				if hit.ID == m.textareaDrag {
					y := min(max(mouse.Y, hit.Y), hit.Y+hit.H-1)
					origin := m.textareaOrigin(hit)
					area := m.inputTextarea(hit.ID)
					if area == nil {
						break
					}
					area.ExtendSelection(mouse.X-origin.X, min(max(y-origin.Y, 0), area.Height()-1))
					if _, released := event.(tea.MouseReleaseMsg); released {
						m.endTextareaDrag()
					}
					return true, nil
				}
			}
		}
		m.endTextareaDrag()
	case tea.MouseWheelMsg:
		m.endTextareaDrag()
		delta := 3
		switch mouse.Button {
		case tea.MouseWheelUp:
			delta = -delta
		case tea.MouseWheelDown:
		default:
			return false, nil
		}
		if m.notification.Covers(mouse.X, mouse.Y) {
			return false, nil
		}
		point := layout.Region{X: mouse.X, Y: mouse.Y, W: 1, H: 1}
		for _, hit := range m.targets {
			if editor := m.profileYAMLEditor(hit.ID); editor != nil && layout.Overlap(hit, point) {
				return editor.Scroll(delta), nil
			}
		}
	}
	return false, nil
}
