package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// Six digits cover even the smallest valid records in a full controller
// response. Reserve the same space for both views, including an empty search.
const (
	connectionCountDigits = 6
	connectionRatioWidth  = 2*connectionCountDigits + len("/")
)

func (m *Model) connectionViewControl() components.Segmented {
	active := "--"
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		active = strconv.Itoa(len(snapshot.Connections))
	}
	closed := strconv.Itoa(len(m.connectionClosedEntries()))
	control := components.Segmented{
		Shape: m.controlShape(), MinCountWidth: connectionCountDigits,
		Items: []components.Segment{
			{ID: "conn.active", Label: m.tr("connections.tab_active"), Count: active},
			{ID: "conn.closed", Label: m.tr("connections.tab_closed"), Count: closed},
		},
		Selected: "conn.active", PointerFocus: m.pagePointer, Focused: m.focus, Hovered: m.hover, Disabled: m.busy || m.quitting,
		Dim: m.dashboardDimmed(), Plain: m.monochrome(),
	}
	if m.connections.closedView {
		control.Selected = "conn.closed"
	}
	return control
}

func (m *Model) connectionSearchBar(width int) (components.SearchBar, bool) {
	control := m.connectionViewControl()
	bar := components.SearchBar{CountWidth: connectionRatioWidth, Stacked: width < connections.TableMinWidth}
	if !bar.Stacked {
		// Keep the full search field, the result count and both two-cell gaps.
		control.Reserve = components.MaxInputWidth + bar.CountWidth + 4
	} else if !m.coreListIdle() || len(m.connectionClosedEntries()) > 0 {
		bar.Functions = m.connectionControls()
		control.Reserve = components.SearchControlWidth(bar.Functions) + 2
	}
	var counted bool
	bar.Scope, counted = control.LayoutWithCount(width)
	if len(bar.Functions.Lines) > 0 {
		// Share the sort row only if the widest ratio fits. A live count
		// gaining a digit must not push the list under the pointer.
		room := width - components.SearchControlWidth(bar.Functions)
		if room < components.SearchControlWidth(bar.Scope) && room > bar.CountWidth {
			bar.CountWidth = 0
		}
	}
	return bar, counted
}

func (m *Model) connectionTotalCount() (int, bool) {
	if m.connections.closedView {
		return len(m.connectionClosedEntries()), true
	}
	if snapshot := m.connectionSnapshot(); snapshot != nil {
		return len(snapshot.Connections), true
	}
	return 0, false
}

func (m *Model) connectionSearchCount(scopeHasTotal bool) string {
	total, available := m.connectionTotalCount()
	if !available {
		return ""
	}
	if strings.TrimSpace(m.connections.search.Value()) == "" {
		if scopeHasTotal {
			return ""
		}
		return strconv.Itoa(total)
	}
	count := fmt.Sprintf("%d / %d", len(m.filteredConnections()), total)
	if len(count) > connectionRatioWidth {
		return strings.ReplaceAll(count, " ", "")
	}
	return count
}

// Matching controls belong to the input; scope and sort remain outside its
// frame and move together above the search on narrow terminals.
func (m *Model) connectionFilterBar(width int) layout.Block {
	bar, counted := m.connectionSearchBar(width)
	fieldWidth, _ := bar.SearchGeometry(width)
	input := m.connections.search
	input.Placeholder = m.tr("connections.search_placeholder")
	controls := m.searchControls()
	search := controls.SearchField(input, "conn.search", "conn.clear", fieldWidth,
		m.connections.Buttons(controls, "conn"), m.connectionFilterInvalid())
	count := m.connectionSearchCount(counted)
	if bar.CountWidth == 0 && count != "" {
		bar.Functions.Lines[0] = layout.Pair(bar.Functions.Lines[0], theme.Render(count, theme.Muted, theme.Background, false), width)
	}
	return bar.Render(search, width, count)
}

func (m *Model) connectionStatus() (string, string) {
	if m.connections.capture.Paused() && (m.connections.closedView || m.connectionSnapshot() != nil) {
		return m.tr("connections.paused") + " " + m.connectionNow().Local().Format("15:04:05"), theme.Warning
	}
	return "", theme.Muted
}

// Collapse only an idle, unfiltered editor. Tab can still move from an open
// editor through all three matching options even when the query is empty.
func (m *Model) compactConnectionSearch(width int) bool {
	if width >= 44 || m.connections.editing || m.connections.search.Value() != "" || m.connections.MatchOptions != (components.MatchOptions{}) {
		return false
	}
	switch m.focus {
	case "conn.search", "conn.case", "conn.word", "conn.regex":
		return false
	}
	return true
}

func (m *Model) compactConnectionToolbar(width int) layout.Block {
	bar, counted := m.connectionViewControl().LayoutWithCount(width)
	if !counted {
		if total := m.connectionSearchCount(false); total != "" && len(total) <= width {
			bar.Lines = append(bar.Lines, theme.Render(total, theme.Muted, theme.Background, false))
		}
	}
	search := m.searchControls().CompactSearch("conn.search", m.tr("navigation.connections.search"))
	if !m.coreListIdle() || len(m.connectionClosedEntries()) > 0 {
		sort := m.connectionControls()
		if components.SearchControlWidth(sort)+components.SearchControlWidth(search) <= width {
			search = components.Join(0, sort, search)
		} else {
			bar.Append(sort)
		}
	}
	bar.Append(search)
	return bar
}
