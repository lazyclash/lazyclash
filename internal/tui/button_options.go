package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
)

func (m *Model) buttonPlain() bool {
	return m.lowColor()
}

func (m *Model) controlShape() components.Shape {
	return components.ShapeFor(m.switchGlyphs.capsule() && !m.lowColor())
}

func (o dashboardOptions) controlShape() components.Shape {
	return components.ShapeFor(o.CapsuleSwitches && !o.PlainButtons)
}

func dashboardButtonOptions(id string, o dashboardOptions, primary bool, surface string) components.ButtonOptions {
	kind := components.ButtonSecondary
	if primary {
		kind = components.ButtonPrimary
	}
	return components.ButtonOptions{Kind: kind, Surface: surface, Focused: o.pointerFocus.Keyboard(o.Focus) == id, Hovered: o.Hover == id, Plain: o.PlainButtons, Dim: o.Dim}
}
