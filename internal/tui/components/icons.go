package components

const (
	IconFocus   = "›"
	IconTest    = "⚡︎"
	IconRefresh = "↻"
	IconMore    = "⋯"
	IconCopy    = "⧉"
	IconPaste   = "⎘"
	IconPause   = "Ⅱ"
	IconResume  = "▶"

	IconSelectClosed = "▾"
	IconSelectOpen   = "▴"

	IconDisclosureClosed = "▸"
	IconDisclosureOpen   = "▾"

	IconScrollUp   = "↑"
	IconScrollDown = "↓"
	IconScrollBoth = "↕"
)

// SelectIcon indicates whether a popup menu is open.
func SelectIcon(open bool) string {
	if open {
		return IconSelectOpen
	}
	return IconSelectClosed
}

// DisclosureIcon marks nested settings and inline details.
func DisclosureIcon(expanded bool) string {
	if expanded {
		return IconDisclosureOpen
	}
	return IconDisclosureClosed
}
