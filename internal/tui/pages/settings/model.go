package settings

import (
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type Model struct {
	PointerFocus bool
	Shortcut     string
}

type Options struct {
	Decorations *widget.Decorations
	Icons       widget.Icons
	IconStyle   string
	Snapshot    app.Snapshot
	Locale      i18n.Localizer

	InitialSnapshot                                                                                             widget.EmptyStateOptions
	BodyHeight                                                                                                  int
	Focus, Hover, OpenSelect, PendingOperation, CoreAction                                                      string
	LanguagePreference, Theme, EffectiveTheme, StartPage, EditorCommand, EffectiveEditorCommand, DownloadMethod string
	Busy, Dim, PlainButtons, Monochrome, HideKeyHints, KeyHintsPending, StateUnavailable, PointerFocus          bool
	Tooltips, CapsuleSwitches, PlainSwitches, ShowKeyHintsPending, HideScrollbars                               bool
	SwitchPosition                                                                                              func(string) *float64
}

type action struct {
	id, label        string
	enabled, primary bool
}

type Card struct {
	layout.Block
	rows    []widget.RowArea
	id      string
	gaps    []cardGap
	heights [spacingLevels]int
}

func (o Options) button(id string, primary bool, surface string) widget.ButtonOptions {
	kind := widget.ButtonSecondary
	if primary {
		kind = widget.ButtonPrimary
	}
	return widget.ButtonOptions{Decorations: o.Decorations, Kind: kind, Surface: surface, Focused: o.Focus == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}

func (o Options) switchOptions(id, surface string) widget.SwitchOptions {
	var position *float64
	if o.SwitchPosition != nil {
		position = o.SwitchPosition(id)
	}
	return widget.SwitchOptions{
		Position: position,
		Surface:  surface, Focused: o.Focus == id, Hovered: o.Hover == id,
		Decorations: o.Decorations, Capsule: o.CapsuleSwitches, Plain: o.PlainSwitches, Dim: o.Dim,
	}
}
