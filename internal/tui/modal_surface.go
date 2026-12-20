package tui

import (
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	modalBackground     = theme.ModalBackground
	inspectorBackground = theme.Panel
)

func (m *Model) dashboardDimmed() bool {
	return m.feedbackDialogOpen() || m.providersOpen || (m.page == "connections" && m.connections.confirming)
}

// Clipping half of a wide character leaves a plain space. Give it the same
// background as the layer beneath the dialog when the final view is painted.
func (m *Model) canvasBackground() string {
	if m.dashboardDimmed() {
		return theme.BackdropBackground
	}
	return theme.Background
}

// Large documents switch to a full-screen dialog on narrow or short terminals.
func (m *Model) canFloatDocument() bool {
	return m.width >= 110 && m.height >= 30
}

// Full-height dialogs leave the last terminal row to the active key hints.
func (m *Model) modalHeight() int {
	if !m.keyHints.hidden && m.width >= 20 && m.height >= 7 {
		return m.height - 1
	}
	return m.height
}

func (m *Model) newModalSurface(width, height int) components.Surface {
	width, height = max(0, min(width, m.width)), max(0, min(height, m.modalHeight()))
	bounds := layout.Region{X: (m.width - width) / 2, Y: (m.height - height) / 2, W: width, H: height}
	outline := (m.lowColor() || m.effectiveTheme() == preferences.ThemeLight) && (width < m.width || height < m.modalHeight())
	m.coverDialog(bounds)
	return components.NewSurface(bounds, m.width, m.height, modalBackground, outline)
}

// coverDialog records the area a dialog occupies in the current frame.
func (m *Model) coverDialog(bounds layout.Region) {
	if m.dialogBounds.W == 0 || m.dialogBounds.H == 0 {
		m.dialogBounds = bounds
		return
	}
	d := m.dialogBounds
	x, y := min(d.X, bounds.X), min(d.Y, bounds.Y)
	m.dialogBounds = layout.Region{X: x, Y: y, W: max(d.X+d.W, bounds.X+bounds.W) - x, H: max(d.Y+d.H, bounds.Y+bounds.H) - y}
}

// The inspector floats against undimmed content and needs a visible edge in every palette.
func (m *Model) newInspectorSurface(bounds layout.Region) components.Surface {
	m.coverDialog(bounds)
	return components.NewSurface(bounds, m.width, m.height, inspectorBackground, true)
}

func (m *Model) resizeDialogMessage() string {
	if m.keyHints.hidden || m.modalHeight() < m.height {
		return m.tr("wizard.enlarge")
	}
	return m.tr("profiles.enlarge")
}

func (m *Model) renderModalNotice(message string) (string, []layout.Region) {
	s := m.newModalSurface(m.width, m.height)
	s.Put(0, 0, layout.Crop(message, m.width))
	return s.Render(""), nil
}
