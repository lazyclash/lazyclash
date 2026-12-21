package settings

import (
	"slices"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

type Model struct {
	Tab          Tab
	PointerFocus bool
	Shortcut     string
	Number       NumberEditor
}

func (m *Model) SelectTab(id string) bool {
	if i := slices.Index(coreSettingsTabs[:], id); i >= 0 {
		m.Tab = Tab(i)
		return true
	}
	return false
}

func IsTabID(id string) bool { return slices.Contains(coreSettingsTabs[:], id) }

func (m *Model) MoveTab(key, focus string) string {
	if focus != m.Tab.ID() {
		return ""
	}
	count := Tab(len(coreSettingsTabs))
	switch key {
	case "left", "h":
		m.Tab = (m.Tab + count - 1) % count
	case "right", "l":
		m.Tab = (m.Tab + 1) % count
	case "home":
		m.Tab = 0
	case "end":
		m.Tab = count - 1
	default:
		return ""
	}
	return m.Tab.ID()
}

func (t Tab) ID() string { return coreSettingsTabs[t] }

type Options struct {
	Icons                                                                                                       components.Icons
	Snapshot                                                                                                    app.Snapshot
	Locale                                                                                                      i18n.Localizer
	Tab                                                                                                         Tab
	Number                                                                                                      *NumberEditor
	InitialSnapshot                                                                                             components.EmptyStateOptions
	BodyHeight                                                                                                  int
	Focus, Hover, OpenSelect, PendingOperation, CoreAction                                                      string
	LanguagePreference, Theme, EffectiveTheme, StartPage, EditorCommand, EffectiveEditorCommand, DownloadMethod string
	Busy, Dim, PlainButtons, Monochrome, HideKeyHints, KeyHintsPending, StateUnavailable, PointerFocus          bool
	Tooltips, CapsuleSwitches, PlainSwitches, ShowKeyHintsPending                                               bool
	SwitchPosition                                                                                              func(string) *float64
}

type action struct {
	id, label        string
	enabled, primary bool
}

type Card struct {
	layout.Block
	rows    []layout.RowArea
	id      string
	gaps    []cardGap
	heights [spacingLevels]int // includes the tallest inactive tab at each level
	padding int                // extra lines reserved for inactive tabs
}

func (o Options) button(id string, primary bool, surface string) components.ButtonOptions {
	kind := components.ButtonSecondary
	if primary {
		kind = components.ButtonPrimary
	}
	return components.ButtonOptions{Kind: kind, Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}

func (o Options) switchOptions(id, surface string) components.SwitchOptions {
	var position *float64
	if o.SwitchPosition != nil {
		position = o.SwitchPosition(id)
	}
	return components.SwitchOptions{
		Position: position,
		Surface:  surface, Focused: o.Focus == id, Hovered: o.Hover == id,
		Capsule: o.CapsuleSwitches, Plain: o.PlainSwitches, Dim: o.Dim,
	}
}
