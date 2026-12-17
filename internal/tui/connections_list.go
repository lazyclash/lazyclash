package tui

import (
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
)

func (m *Model) connectionSource() connections.Source {
	return connections.Source{Live: m.connectionSnapshot(), Archive: m.connectionClosedEntries(),
		Closed: m.connections.closedView, Rates: m.connections.capture.DisplayRates(), ObservedAt: m.connectionNow()}
}

func (m *Model) connectionFilter() connections.Filter {
	return connections.Filter{Query: m.connections.search.Value(), MatchOptions: m.connections.MatchOptions}
}

func (m *Model) connectionListView() connections.ListView {
	return connections.ListView{Source: m.connectionSource(), Locale: m.locale, ControlState: m.searchControls(),
		Selected: m.connections.selected, Detail: m.connections.detail, DetailCurrent: m.connections.detailGeneration == m.connections.capture.Generation(),
		Order: m.connections.sort, Reversed: m.connections.sortReversed, CanSort: m.canSortConnections(), Light: m.effectiveTheme() == preferences.ThemeLight}
}

// The frame spans focus repair, help, toolbar and painting. Never carry rows
// into the next message, even if a source reuses its slice and timestamp.
type connectionFrame struct {
	rows          connections.Matches
	invalidFilter bool
}

func (m *Model) beginConnectionFrame() func() {
	rows, err := m.connectionSource().Filter(m.connectionFilter(), m.connections.sort, m.connections.sortReversed)
	m.connections.frame = &connectionFrame{rows: rows, invalidFilter: err != nil}
	return func() { m.connections.frame = nil }
}

func (m *Model) filteredConnections() connections.Matches {
	if frame := m.connections.frame; frame != nil {
		return frame.rows
	}
	rows, _ := m.connectionSource().Filter(m.connectionFilter(), m.connections.sort, m.connections.sortReversed)
	return rows
}

func (m *Model) connectionFilterInvalid() bool {
	if frame := m.connections.frame; frame != nil {
		return frame.invalidFilter
	}
	_, err := m.connectionFilter().Matcher()
	return err != nil
}

func (m *Model) connectionClosedEntries() connections.Rows {
	return m.connections.capture.Archive()
}

func (m *Model) connectionRowKey(c controller.Connection) string {
	return connections.RowKey(c, m.connections.closedView)
}
