package tui

import (
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) connectionNow() time.Time {
	return m.connections.capture.DisplayTime(m.connectionObservedAt())
}

func (m *Model) connectionObservedAt() time.Time {
	if observed := m.runtime.observed[app.RuntimeConnections]; !observed.IsZero() {
		return observed
	}
	if !m.runtime.snapshot.ObservedAt.IsZero() {
		return m.runtime.snapshot.ObservedAt
	}
	return time.Now()
}

func (m *Model) connectionControls() layout.Block {
	o := m.searchControls().Button("conn.sort")
	o.Kind, o.Selectable = components.ButtonText, true
	o.Disabled = m.busy || m.quitting || !m.canSortConnections()
	o.Compact, o.AlignLeft = true, true
	o.Width = connections.SortLabelWidth(m.locale)
	value := components.Button(m.connections.sort.Label(m.connections.sortReversed, m.locale, m.icons()), o)
	b := layout.Block{Lines: []string{value}}
	if !o.Disabled {
		b.Targets = []layout.Region{{ID: "conn.sort", W: ansi.StringWidth(value), H: 1}}
	}
	return b
}

func (m *Model) connectionToolbarRows(width int) int {
	var rows int
	if m.compactConnectionSearch(width) {
		rows = len(m.compactConnectionToolbar(width).Lines)
	} else {
		bar, _ := m.connectionSearchBar(width)
		rows = bar.Rows(width) + 1
	}
	if status, _ := m.connectionStatus(); status != "" {
		rows++
	}
	return rows
}

func (m *Model) connectionSearchWidth(width int) int {
	bar, _ := m.connectionSearchBar(width)
	return bar.InputWidth(width)
}

func (m *Model) connectionsToolbar(width, rows int) layout.Block {
	compact := m.compactConnectionSearch(width)
	var b layout.Block
	if compact {
		b = m.compactConnectionToolbar(width)
	} else {
		b = m.connectionFilterBar(width)
	}
	status, color := m.connectionStatus()
	if status != "" {
		b.Lines = append(b.Lines, theme.Render(layout.Crop(status, width), color, theme.Background, false))
	}
	if width >= connections.TableMinWidth {
		b.Append(m.connectionListView().Table(nil, width))
	} else if !compact {
		b.Lines = append(b.Lines, theme.Render(strings.Repeat("─", width), theme.Divider, theme.Background, false))
	}
	b.ClipRows(width, 0, rows)
	return b
}

func (m *Model) connectionBodyPrefix(width int, hasRows bool) layout.Block {
	var body layout.Block
	if m.dashboardOptions().BodyTopRows == 0 {
		body = m.connectionsToolbar(width, m.connectionToolbarRows(width))
	}
	if !hasRows {
		height := max(2, dashboardGeometry(m.dashboardOptions()).height-len(body.Lines))
		body.Append(m.emptyState(width, height, m.connectionsEmptyState()))
		return body
	}
	for _, diagnostic := range []struct {
		message string
		err     error
	}{{m.runtime.snapshot.Error, m.runtime.snapshot.Diagnostic}, {m.runtime.snapshot.ConnectionsError, m.runtime.snapshot.ConnectionsDiagnostic}} {
		if !m.connections.closedView && diagnostic.message != "" {
			message := m.locale.Diagnostic(diagnostic.message, diagnostic.err)
			line := theme.Render(layout.Clean(message), theme.Error, theme.Background, false)
			body.Lines = append(body.Lines, strings.Split(layout.Wrap(line, max(1, width)), "\n")...)
		}
	}
	return body
}

func (m *Model) connectionTargets(width int) []layout.Region {
	list := m.filteredConnections()
	body := m.connectionBodyPrefix(width, len(list) > 0)
	m.connectionListView().AppendTargets(&body, list, width)
	return body.Targets
}

func (m *Model) connectionWindow(width, height int) connections.Window {
	list := m.filteredConnections()
	body := m.connectionBodyPrefix(width, len(list) > 0)
	return m.connectionListView().Window(body, list, width, height, m.scroll)
}

func (m *Model) connectionsBody(width int) (string, []layout.Region) {
	body := m.connectionWindow(width, -1)
	return strings.Join(body.Lines, "\n"), body.Targets
}

func (m *Model) connectionFocusValid() bool {
	list := m.filteredConnections()
	if key, ok := strings.CutPrefix(m.focus, "connection."); ok {
		return list.Index(key, m.connections.selectedIndex, m.connections.closedView) >= 0
	}
	g := dashboardGeometry(m.dashboardOptions())
	leading := m.connectionBodyPrefix(g.width, len(list) > 0)
	for _, target := range append(leading.Targets, m.fixedContentTargets()...) {
		if target.ID == m.focus {
			return true
		}
	}
	return false
}

func (m *Model) connectionsEmptyState() components.EmptyStateOptions {
	state := components.EmptyStateOptions{Title: m.tr("connections.empty")}
	if m.connections.closedView {
		state.Title = m.tr("connections.closed_empty")
	}
	if strings.TrimSpace(m.connections.search.Value()) != "" {
		if m.connectionFilterInvalid() {
			return components.EmptyStateOptions{Title: m.tr("connections.invalid_regex"), Error: true,
				ActionID: "conn.reset-filter", ActionLabel: m.tr("empty.clear_filters")}
		}
		if total, _ := m.connectionTotalCount(); total > 0 {
			state = components.EmptyStateOptions{Title: m.tr("connections.no_matches"),
				ActionID: "conn.reset-filter", ActionLabel: m.tr("empty.clear_filters")}
		}
	}
	if m.connections.closedView {
		return state
	}
	if core, ok := m.coreEmptyState(); ok {
		return core
	}
	for _, diagnostic := range []struct {
		message string
		err     error
	}{{m.runtime.snapshot.Error, m.runtime.snapshot.Diagnostic}, {m.runtime.snapshot.ConnectionsError, m.runtime.snapshot.ConnectionsDiagnostic}} {
		if diagnostic.message != "" {
			return components.EmptyStateOptions{Title: m.tr("empty.read_failed"), Detail: m.locale.Diagnostic(diagnostic.message, diagnostic.err),
				ActionID: "conn.retry", ActionLabel: m.tr("empty.retry"), ActionKind: components.ButtonPrimary, InlineAction: true, Error: true, Disabled: m.runtime.pending}
		}
	}
	if m.connectionSnapshot() == nil {
		state.Title = m.tr("connections.loading")
		if m.runtime.received && (m.runtime.snapshot.State == "unavailable" || m.runtime.snapshot.State == "unsupported") {
			state.Title, state.Error = m.tr("empty.read_failed"), true
			state.Detail = m.tr("connections.unavailable_hint")
			state.ActionID, state.ActionLabel, state.Disabled = "conn.retry", m.tr("empty.retry"), m.runtime.pending
			state.ActionKind, state.InlineAction = components.ButtonPrimary, true
		}
		return state
	}
	return state
}
