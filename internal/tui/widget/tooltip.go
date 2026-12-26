package widget

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const TooltipIcon = "ⓘ"

func (icons Icons) TooltipLabel(b layout.Tooltip, label, surface string, width int, hover string, dim, interactive bool) layout.Block {
	width = max(1, width)
	icon := ansi.Truncate(icons.Slot(TooltipIcon), width, "")
	iconWidth := ansi.StringWidth(icon)
	// Reflow only the final line if its label and help slot cannot fit
	// together. Earlier lines can still use the full width.
	lines := strings.Split(lipgloss.Wrap(label, width, "/"), "\n")
	last := len(lines) - 1
	if room := width - 1 - iconWidth; ansi.StringWidth(lines[last]) > room {
		if room >= 2 {
			tail := lipgloss.Wrap(lines[last], room, "/")
			lines = append(lines[:last], strings.Split(tail, "\n")...)
		} else {
			// A wide character, space and icon cannot share this line.
			lines = append(lines, "")
		}
		last = len(lines) - 1
	}
	x := ansi.StringWidth(lines[last])
	if x > 0 {
		lines[last] += " "
		x++
	}
	iconColor := theme.Muted
	if hover == b.ID() {
		iconColor = theme.Accent
	}
	lines[last] += theme.Render(icon, iconColor, surface, dim)
	for y, line := range lines {
		lines[y] = theme.Render(line, theme.Foreground, surface, dim)
	}
	block := layout.Block{Lines: lines}
	// Only the screen layout collects pointer targets. Keyboard navigation
	// measures the same labels without adding a stop for the icon.
	if interactive {
		block.Targets = []layout.Region{{ID: b.ID(), Tooltip: b, X: x, Y: last, W: iconWidth, H: 1}}
	}
	return block
}
