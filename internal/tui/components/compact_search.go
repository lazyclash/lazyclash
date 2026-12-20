package components

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// CompactSearch opens the regular search editor from a one-line toolbar.
func (s ControlState) CompactSearch(id, label string) layout.Block {
	o := s.Button(id)
	o.Kind, o.Compact, o.Selectable, o.Disabled = ButtonText, true, true, s.Disabled
	if label == "/" {
		o.Kind = ButtonIcon
	}
	value := Button(label, o)
	b := layout.Block{Lines: []string{value}}
	if !s.Disabled {
		b.Targets = []layout.Region{{ID: id, W: ansi.StringWidth(value), H: 1}}
	}
	return b
}
