package tui

import (
	"slices"
	"sort"
	"strings"

	"charm.land/bubbles/v2/help"
	bubbleskey "charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Fit complete shortcuts to one row. On a small terminal the page's active
// command and the way back take priority over shell preferences.
func dashboardKeyHints(o dashboardOptions) (string, layout.Region) {
	width := max(0, o.Width-4)
	tail := o.Locale.T("dashboard.footer.hideHints")
	minGap := 2
	compact := o.Page != "" && width < 50 && !o.OverlayOwnsKeys
	hasTip := o.tooltips != nil && o.tooltips.focused(o.Focus).ID != ""
	info := o.Locale.T("tooltip.shortcut")
	if o.EditingInput {
		info = o.Locale.T("tooltip.editShortcut")
	}
	click := o.Locale.T("navigation.profiles.click")
	bindings := slices.Clone(o.Hints)
	if o.Help != "" {
		bindings = shortcuts.Legend(o.Help)
	}
	if !o.OverlayOwnsKeys {
		bindings = combineFooterKeys(o.Page, bindings)
	}
	var hintTarget layout.Region
	var compactSuffix string
	if o.OverlayOwnsKeys {
		tail = o.Locale.T("dashboard.footer.hideHintsAfterClose")
		if hasTip {
			tail = info
		}
		if len(bindings) > 0 && (!hasTip || o.EditingInput && !o.tooltips.focused(o.Focus).TooltipOnly()) &&
			ansi.StringWidth(bindings.String())+minGap+ansi.StringWidth(tail) > width {
			// Keep the dialog's primary editing and exit keys on a short footer.
			tail, minGap = "", 0
		}
	} else if o.installLanguageName != "" && o.Width >= minInstallColumns {
		tail, hintTarget, compact = o.installLanguageTail(width, compact, bindings)
		if compact {
			// Fit the ordinary compact controls, including Esc, in the
			// remaining space to the left of the language shortcut.
			compactSuffix = "  " + tail
			width -= ansi.StringWidth(compactSuffix)
			tail, minGap = "", 0
		}
	} else if compact {
		tail, minGap = "", 0
	} else if o.EditingInput {
		tail = "Esc → " + tail
	} else if width >= 36 {
		quit := " · " + o.Locale.T("dashboard.footer.quit")
		primaryWidth := 0
		for _, hint := range bindings {
			if h := hint.Help(); primaryHintKey(h.Key) == shortcuts.Activate.Help().Key || h.Key == click {
				primaryWidth = ansi.StringWidth(h.Key) + 1 + ansi.StringWidth(h.Desc)
				break
			}
		}
		if hasTip {
			primaryWidth = max(primaryWidth, ansi.StringWidth(info))
		}
		if primaryWidth+ansi.StringWidth(tail+quit)+minGap <= width {
			tail += quit
		} else {
			// Leave room for the focused action before the optional quit hint.
			minGap = 1
			if primaryWidth+ansi.StringWidth(tail)+minGap > width {
				tail = toggleKeyHintsKey.Help().Key
			}
		}
	}
	if ansi.StringWidth(tail) > width {
		fallback := toggleKeyHintsKey.Help().Key
		if o.EditingInput || o.OverlayOwnsKeys {
			fallback = "Esc"
		}
		return helpText(layout.Crop(fallback, width), theme.ShellBackground, o.Dim), layout.Region{}
	}
	if len(bindings) == 0 {
		bindings = shortcuts.Legend(o.Locale.T("dashboard.footer.default"))
	}
	if o.tooltips != nil && o.tooltips.open != "" {
		dismiss := o.Locale.T("tooltip.dismiss")
		tip := tooltipAnchor(o.tooltips.anchors, o.tooltips.open).Tooltip
		if tip.OnFocus || tip.KeepKeyHints {
			// The focused action still accepts its usual activation keys.
			bindings = slices.DeleteFunc(bindings, isBackHint)
		} else {
			bindings = nil
		}
		bindings.Group(dismiss)
	}
	if hasTip && !o.OverlayOwnsKeys && o.tooltips.open == "" {
		bindings.Group(info)
	}
	bindings = slices.DeleteFunc(bindings, func(b bubbleskey.Binding) bool {
		return !b.Enabled() || b.Help().Key == shortcuts.HideHints.Help().Key || b.Help().Key == shortcuts.Quit.Help().Key
	})
	narrowProxy := o.Page == "proxies" && o.Width < sidebarMinWidth
	priority := func(label string) int {
		label = primaryHintKey(label)
		if label == click {
			return -4
		}
		if compact {
			switch {
			case label == "Enter":
				return -4
			case label == shortcuts.ReturnRule.Help().Key, label == "→" && o.Page == "rules", label == "End" && o.Page == "logs":
				return -3
			case label == "/", label == "p" && o.Page == "connections", label == "f" && o.Page == "logs":
				return -2
			case label == "Esc", label == "←":
				return -1
			}
		}
		return keyHintPriority(label, narrowProxy)
	}
	sort.SliceStable(bindings, func(i, j int) bool {
		return priority(bindings[i].Help().Key) < priority(bindings[j].Help().Key)
	})
	view := help.Model{ShortSeparator: " · "}
	available := max(0, width-ansi.StringWidth(tail)-minGap)
	if compact {
		view.ShortSeparator = "  "
		// A bare Esc may be all that fits beside a long, translated action.
		if width >= 12 && slices.ContainsFunc(bindings, isBackHint) {
			tail = shortcuts.Back.Help().Key
			available -= ansi.StringWidth(tail) + 1
		}
	}
	// The short help style is unadorned here. Measure each binding once and
	// render the selected slice once, instead of rendering every prefix.
	separatorWidth := ansi.StringWidth(view.ShortSeparator)
	var selected []bubbleskey.Binding
	searchEnabled := o.Page == "proxies" && !o.Busy && !o.Dim && !o.SidebarOpen && !o.EditingInput && !o.OverlayOwnsKeys
	used := 0
	for _, binding := range bindings {
		h := binding.Help()
		if compact && tail == "Esc" && isBackHint(binding) {
			continue
		}
		x := used
		if len(selected) > 0 {
			x += separatorWidth
		}
		itemWidth := ansi.StringWidth(h.Key) + 1 + ansi.StringWidth(h.Desc)
		// A secondary key must not displace the action or the reserved Esc.
		if key := primaryHintKey(h.Key); key != h.Key && x+itemWidth > available {
			if isBackHint(binding) {
				key = "Esc"
			}
			binding.SetHelp(key, h.Desc)
			h = binding.Help()
			itemWidth = ansi.StringWidth(key) + 1 + ansi.StringWidth(h.Desc)
		}
		if x+itemWidth > available {
			if compact && len(selected) == 0 && h.Key == "Enter" && itemWidth <= width {
				tail, available = "", width
			} else {
				continue
			}
		}
		selected = append(selected, binding)
		used = x + itemWidth
		if searchEnabled && h.Key == shortcuts.Search.Help().Key {
			hintTarget = layout.Region{ID: "proxies.search-hint", X: x, W: itemWidth, H: 1}
		}
	}
	left := strings.TrimSpace(view.ShortHelpView(selected))
	leftWidth := ansi.StringWidth(left)
	if compact {
		if tail == "Esc" {
			for _, b := range bindings {
				if h := b.Help(); isBackHint(b) && leftWidth+2+ansi.StringWidth("Esc "+h.Desc) <= width {
					tail = "Esc " + h.Desc
					break
				}
			}
		}
		if tail == "" && !o.EditingInput && leftWidth+2+ansi.StringWidth(o.Locale.T("dashboard.footer.hideHints")) <= width {
			tail = o.Locale.T("dashboard.footer.hideHints")
		}
	}
	// Keep the way out discoverable when a field's F1 hint takes the
	// last few cells that would otherwise hold the cancel action.
	if o.OverlayOwnsKeys && o.EditingInput && hasTip && tail == info && slices.ContainsFunc(bindings, isBackHint) && !slices.ContainsFunc(selected, isBackHint) {
		tail = layout.Crop("Esc  F1", width-leftWidth)
	}
	if width >= 3 && o.OverlayOwnsKeys && tail == "" && slices.ContainsFunc(bindings, isBackHint) && !strings.Contains(left, "Esc ") {
		if left == "" {
			left = "Esc"
		} else if leftWidth+6 <= width {
			left += " · Esc"
		}
		leftWidth = ansi.StringWidth(left)
	}
	gap := strings.Repeat(" ", width-leftWidth-ansi.StringWidth(tail))
	tail += compactSuffix
	line := helpText(left, theme.ShellBackground, o.Dim) + theme.Render(gap, theme.Muted, theme.ShellBackground, o.Dim) + helpText(tail, theme.ShellBackground, o.Dim)
	if hintTarget.ID != "" && o.Hover == hintTarget.ID {
		start, end := hintTarget.X, hintTarget.X+hintTarget.W
		label := ansi.Cut(left+gap+tail, start, end)
		line = ansi.Cut(line, 0, start) + theme.Render(label, theme.Foreground, theme.ShellBackground, false) + ansi.Cut(line, end, o.Width-4)
	}
	return line, hintTarget
}

func isBackHint(b bubbleskey.Binding) bool {
	key := b.Help().Key
	return primaryHintKey(key) == shortcuts.Back.Help().Key || key == "←/Esc"
}

// Keep the search key "/" and paired navigation keys like PgUp/PgDn intact.
func primaryHintKey(label string) string {
	switch first, _, _ := strings.Cut(label, "/"); first {
	case "Enter", "Esc", "←", "→", "f":
		return first
	}
	return label
}

// Only combine aliases for the same available action, never unrelated controls
// that happen to share a translation. The caller owns a copy of the bindings.
func combineFooterKeys(page string, bindings shortcuts.Hints) shortcuts.Hints {
	if page != "proxies" && page != "logs" && page != "connections" {
		return bindings
	}
	for i, b := range bindings {
		h := b.Help()
		if !b.Enabled() || (h.Key != "Enter" && h.Key != "f") {
			continue
		}
		for j := i + 1; j < len(bindings); j++ {
			other := bindings[j].Help()
			if !bindings[j].Enabled() || h.Desc != other.Desc {
				continue
			}
			keys := h.Key + "/" + other.Key
			switch page + ":" + keys {
			case "proxies:Enter/t", "proxies:Enter/T",
				"logs:f/Space", "logs:f/空格", "logs:Enter/f", "logs:Enter/End",
				"connections:Enter/p", "connections:Enter/v", "connections:Enter/s":
				bindings[i].SetHelp(keys, h.Desc)
				return slices.Delete(bindings, j, j+1)
			}
		}
	}
	return bindings
}

func keyHintPriority(label string, narrowProxy bool) int {
	switch label {
	case "Enter", "o", shortcuts.ReturnRule.Help().Key:
		return 0
	case "/", "?", "F1":
		return 1
	case "↑↓", "↑↓←→", "←→", "→":
		if narrowProxy {
			return 4
		}
		return 2
	case "t", "T":
		if narrowProxy {
			return 3
		}
		return 4
	case "f":
		if narrowProxy {
			return 3
		}
		return 5
	case "Esc":
		if narrowProxy {
			return 2
		}
		return 3
	case "←":
		return 3
	case "Tab":
		return 4
	default:
		return 5
	}
}
