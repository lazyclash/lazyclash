package settings

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type NumberEditor struct {
	ID      string
	Input   textinput.Model
	Invalid bool
	Retry   *NumberChange
}

func NumberSetting(id string, s mihomo.GeneralSettings) (key, value string, enabled bool) {
	if id == "settings.geoUpdateInterval" {
		return "geo-update-interval", s.GeoUpdateInterval, s.GeoAutoUpdate == "on"
	}
	return "", "", false
}

func (e *NumberEditor) row(label string, width int, surface string) layout.Block {
	const numberWidth = 15
	caption := widget.InputLabel{Text: label}
	fields := widget.NewFieldLayout(width, numberWidth, widget.BasicIcons, caption)
	if fields.Offset > 0 {
		// Match the value column of the surrounding settings rows.
		fields.Offset, fields.Width = width-numberWidth, numberWidth
	}
	return fields.Input(&e.Input, widget.InputOptions{
		ID: e.ID, Surface: surface, Compact: true, Focused: true, Invalid: e.Invalid,
	}, caption)
}

func (e *NumberEditor) Open(id, value string) tea.Cmd {
	// A failed save may outlive this page or the last good snapshot.
	// Never offer a draft over a newer value read from the service.
	if retry := e.Retry; retry != nil && retry.ID == id && retry.Previous == value {
		value = retry.Draft
	}
	input := textinput.New()
	input.Prompt = ""
	input.SetValue(value)
	input.CursorEnd()
	*e = NumberEditor{ID: id, Input: input}
	return e.Input.Focus()
}

type NumberChange struct {
	ID, Key, Previous, Value, Draft string
	Step                            int
}

func (e *NumberEditor) Update(msg tea.Msg, current mihomo.GeneralSettings, installed bool) (NumberChange, tea.Cmd) {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "esc" {
			*e = NumberEditor{}
			return NumberChange{}, nil
		}
		if step, submit := widget.InputExit(key); submit {
			if key.IsRepeat {
				return NumberChange{}, nil
			}
			key, previous, enabled := NumberSetting(e.ID, current)
			draft := e.Input.Value()
			if !enabled || !installed {
				*e = NumberEditor{}
				return NumberChange{}, nil
			}
			next, err := current.With(key, strings.TrimSpace(draft))
			if err != nil {
				e.Invalid = true
				return NumberChange{}, nil
			}
			_, value, _ := NumberSetting(e.ID, next)
			change := NumberChange{ID: e.ID, Key: key, Previous: previous, Value: value, Draft: draft, Step: step}
			*e = NumberEditor{}
			return change, nil
		}
	}
	var cmd tea.Cmd
	before := e.Input.Value()
	e.Input, cmd = e.Input.Update(msg)
	if e.Input.Value() != before {
		e.Invalid = false
	}
	return NumberChange{}, cmd
}
