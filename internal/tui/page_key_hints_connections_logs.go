package tui

import (
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func (m *Model) connectionsContextHelp() string { return m.connectionHints().String() }

func (m *Model) connectionHints() shortcuts.Hints {
	tr := m.tr
	if m.connections.editing {
		return shortcuts.Legend(tr("navigation.connections.searching"))
	}
	if m.connections.confirming {
		action := "cancel"
		if m.focus == "conn.confirm" {
			action = "confirm"
		}
		return shortcuts.Legend(tr("navigation.connections.confirming", tr("navigation.connections.action."+action)))
	}
	if m.focus == "conn.close-all" {
		if m.canCloseAllConnections() {
			return shortcuts.Legend(tr("connections.close_all_hint"))
		}
		return shortcuts.Legend(tr("navigation.connections.controls"))
	}
	if m.connections.detail != nil {
		var parts shortcuts.Hints
		if m.focus == "conn.back" {
			parts.Add(shortcuts.Activate, tr("navigation.connections.action.back"))
		} else if m.focus == "conn.close" && m.canCloseDetail() {
			parts.Add(shortcuts.Activate, tr("navigation.connections.action.close"))
		}
		parts.Group(tr("navigation.connections.detail"))
		return parts
	}
	var parts shortcuts.Hints
	action := ""
	switch m.focus {
	case "conn.retry":
		parts.Group(tr("empty.connections.retry_hint"))
	case "conn.search":
		action = "search"
	case "conn.clear":
		action = "clear"
	case "conn.reset-filter":
		parts.Group(tr("empty.clear_filters_hint"))
	case "conn.case", "conn.word", "conn.regex":
		action = strings.TrimPrefix(m.focus, "conn.")
	case "conn.active":
		action = "active"
	case "conn.closed":
		action = "closed"
	case "conn.clear-history":
		if m.canClearConnectionHistory() {
			return shortcuts.Legend(tr("navigation.connections.action.clear_history") + " · " + tr("connections.clear_history_scope"))
		}
	case "conn.sort":
		action = "sort"
	case "conn.pause":
		if m.connections.capture.Paused() {
			action = "resume"
		} else if m.connectionSnapshot() != nil {
			action = "pause"
		}
	}
	width := dashboardBodyWidth(m.dashboardOptions())
	sortTarget := m.connections.sort.Target(width)
	if strings.HasPrefix(m.focus, "conn.sort.") {
		action = "column"
		if m.focus == sortTarget {
			action = "reverse"
			if m.connections.sortReversed {
				action = "default_sort"
			}
		}
	}
	list := m.filteredConnections()
	canClose := false
	focused, row := strings.CutPrefix(m.focus, "connection.")
	if index := m.selectedConnectionIndex(list); index >= 0 {
		if row && focused == m.connections.selected {
			action = "details"
		}
		// A paused list can still include a connection that has ended.
		canClose = !m.connections.closedView && m.connectionActive(list.At(index))
	}
	if action != "" {
		parts.Add(shortcuts.Activate, tr("navigation.connections.action."+action))
	}
	parts.Add(shortcuts.Search, tr("navigation.connections.search"))
	if m.connections.closedView {
		parts.Add(shortcuts.ConnectionView, tr("navigation.connections.active"))
	} else {
		parts.Add(shortcuts.ConnectionView, tr("navigation.connections.closed"))
	}
	if len(list) > 0 {
		parts.Group(tr("navigation.connections.browse"))
	}
	if m.canSortConnections() {
		sortHint := tr("navigation.connections.sort")
		if width >= connections.TableMinWidth && sortTarget == "" && (m.connections.sort != connections.ByNewest || m.connections.sortReversed) {
			// The selected column can disappear when the terminal is resized.
			sortHint += " (" + m.connections.sort.Label(m.connections.sortReversed, m.locale, m.icons()) + ")"
		}
		parts.Add(shortcuts.Sort, sortHint)
	}
	if m.connections.capture.Paused() {
		parts.Add(shortcuts.PauseConnections, tr("navigation.connections.resume"))
	} else if m.connectionSnapshot() != nil {
		parts.Add(shortcuts.PauseConnections, tr("navigation.connections.pause"))
	}
	if canClose {
		parts.Add(shortcuts.ReviewConnection, tr("navigation.connections.review"))
	}
	parts.Group(tr("navigation.connections.controls"))
	return parts
}
