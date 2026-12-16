package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The entire note fits or none of it does. Numeric signs keep the meaning
// visible without color, and the marks share the row's ordinary background.
func (m *Model) workspaceOperationNote(count profilepage.OverrideCount, label, background string, width int) string {
	available := width - ansi.StringWidth(label) - 1
	if count.Unavailable {
		text := m.tr("customization.workspace.count_unavailable")
		if available < 1 {
			return ""
		}
		if ansi.StringWidth(text) > available {
			text = "!"
		}
		return theme.Render(text, theme.Muted, background, false)
	}
	var parts []string
	if count.Added != 0 {
		parts = append(parts, theme.Render("+"+strconv.Itoa(count.Added), theme.Success, background, false))
	}
	if count.Removed != 0 {
		parts = append(parts, theme.Render("−"+strconv.Itoa(count.Removed), theme.Error, background, false))
	}
	note := strings.Join(parts, " ")
	if ansi.StringWidth(note) > available {
		return ""
	}
	return note
}
