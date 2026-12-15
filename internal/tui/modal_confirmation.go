package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

// A two-button confirmation shows the entire warning and both actions or
// neither action. The caller owns the fallback notice and the operation.
func (m *Model) confirmationBlock(width int, title string, details []string, cancel, confirm components.FooterButton) layout.Block {
	inner := width - 2*components.DialogPadding
	if inner < max(cancel.Width(), confirm.Width()) {
		return layout.Block{}
	}
	b := layout.Block{Lines: strings.Split(layout.Wrap(title, inner), "\n")}
	b.Blank()
	for _, detail := range details {
		b.Lines = append(b.Lines, strings.Split(layout.Wrap(detail, inner), "\n")...)
	}
	b.Blank()
	b.Append(components.FooterButtons(inner, cancel, confirm))
	if len(b.Lines)+2 > m.modalHeight() {
		return layout.Block{}
	}
	return b
}

func (m *Model) paintConfirmation(base string, width int, b layout.Block) (string, []layout.Region) {
	surface := m.newModalSurface(width, len(b.Lines)+2)
	hits := surface.PutBlock(components.DialogPadding, 1, b)
	return surface.Render(base), hits
}

func (m *Model) confirmationKey(key tea.KeyPressMsg, focus *string, prefix string, activate func(string) tea.Cmd) tea.Cmd {
	cancel, confirm := prefix+".cancel", prefix+".confirm"
	if key.IsRepeat {
		return nil
	}
	switch key.String() {
	case "esc":
		return activate(cancel)
	case "tab", "shift+tab", "left", "right", "h", "l":
		*focus = nextConfirmationFocus(*focus, cancel, confirm, len(m.targets) > 0)
	case "enter":
		if *focus == cancel || m.targetVisible(*focus) {
			return activate(*focus)
		}
	}
	return nil
}

// With two actions, forward and reverse traversal have the same next stop.
// Unknown focus and hidden actions always lead back to the safe exit.
func nextConfirmationFocus(current, cancel, confirm string, visible bool) string {
	if current == cancel && visible {
		return confirm
	}
	return cancel
}
