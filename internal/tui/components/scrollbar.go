package components

import "github.com/nelvko/lazyclash/internal/tui/theme"

// Scrollbar returns one read-only cell per rail row, or nil without overflow.
// top, visible and total count items; height counts terminal rows.
func Scrollbar(height, top, visible, total int, surface string) []string {
	return scrollbar(height, top, visible, total, surface, theme.Divider)
}

// SelectScrollbar replaces the right border, including for wrapped options.
func SelectScrollbar(height, top, visible, total int) []string {
	return scrollbar(height, top, visible, total, theme.Raised, theme.Border)
}

func scrollbar(height, top, visible, total int, surface, trackColor string) []string {
	if height < 1 || visible < 1 || total <= visible {
		return nil
	}
	thumbHeight := max(1, height*visible/total)
	lastTop := total - visible
	thumbTop := min(max(0, top), lastTop) * (height - thumbHeight) / lastTop
	// The strokes remain distinct when the terminal strips their colors.
	track := theme.Render("│", trackColor, surface, false)
	thumb := theme.Render("┃", theme.Muted, surface, false)
	cells := make([]string, height)
	for i := range cells {
		cells[i] = track
		if i >= thumbTop && i < thumbTop+thumbHeight {
			cells[i] = thumb
		}
	}
	return cells
}
