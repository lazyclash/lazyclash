package tui

import (
	"context"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type connectionCloseRequest struct {
	start        time.Time
	job          uint64
	acknowledged time.Time
}

type connectionsState struct {
	search  textinput.Model
	editing bool
	components.MatchOptions

	selected         string
	selectedIndex    int
	detailViewport   *viewport.Model
	detailBounds     layout.Region
	detail           *controller.Connection
	confirming       bool
	closeRequests    map[string]connectionCloseRequest
	closedView       bool
	capture          connections.Capture
	frame            *connectionFrame
	detailHistorical bool
	detailClosedAt   time.Time
	detailGeneration uint64
	sort             connections.Sort
	sortReversed     bool
}

func newConnectionsState(locale i18n.Localizer) connectionsState {
	return connectionsState{search: components.NewSearchInput(locale.T("model.connection_search"), 256, theme.Background)}
}

func (m *Model) observeConnections(at time.Time) {
	snapshot := m.runtime.snapshot
	if observed := m.runtime.observed[app.RuntimeConnections]; !observed.IsZero() {
		snapshot.ObservedAt = observed
	}
	if m.connections.capture.Observe(snapshot, at, m.runtime.source.Installation) {
		clear(m.connections.closeRequests)
		if m.connections.confirming {
			m.connections.confirming = false
			m.hover, m.focus = "", "conn.active"
		}
	}
	m.reconcileConnections()
}

// A fresh observation after DELETE can rearm a still-active connection.
func (s *connectionsState) allowCloseRetry(at time.Time) {
	for id, request := range s.closeRequests {
		if !request.acknowledged.IsZero() && at.After(request.acknowledged) {
			delete(s.closeRequests, id)
		}
	}
}

func (s *connectionsState) finishCloseRequest(result resultMsg) {
	for id, request := range s.closeRequests {
		if request.job != result.id {
			continue
		}
		if result.actionSucceeded {
			request.acknowledged = time.Now()
			s.closeRequests[id] = request
		} else {
			delete(s.closeRequests, id)
		}
	}
}

// A foreground service read can observe a stop or replacement before the stream
// receives the corresponding status event and clears its previous sample.
func (m *Model) liveConnectionSnapshot() *controller.ConnectionSnapshot {
	sample := &m.runtime.snapshot
	if !m.runtime.received || sample.State != "ready" || sample.Connections == nil {
		return nil
	}
	if m.snapshotReady {
		if state, _ := m.corePageState(); state != "" {
			return nil
		}
		current, observed := m.snapshot.Service, sample.Service
		if current.PID > 0 && observed.PID > 0 && current.PID != observed.PID {
			return nil
		}
		if current.StartTimestampMonotonic > 0 && observed.StartTimestampMonotonic > 0 && current.StartTimestampMonotonic != observed.StartTimestampMonotonic {
			return nil
		}
	}
	return sample.Connections
}

// Pause freezes the displayed sample. Close actions still use the live one.
func (m *Model) connectionSnapshot() *controller.ConnectionSnapshot {
	return m.connections.capture.Snapshot(m.liveConnectionSnapshot())
}

func (m *Model) selectedConnectionIndex(list connections.Matches) int {
	return list.Index(m.connections.selected, m.connections.selectedIndex, m.connections.closedView)
}

func (m *Model) reconcileConnections() {
	previousIndex := m.connections.selectedIndex
	list := m.filteredConnections()
	if index := m.selectedConnectionIndex(list); index >= 0 {
		m.connections.selectedIndex = index
	} else {
		m.connections.selected = ""
		if len(list) > 0 {
			m.connections.selectedIndex = min(m.connections.selectedIndex, len(list)-1)
			m.connections.selected = m.connectionRowKey(list.At(m.connections.selectedIndex))
		}
	}
	if m.page == "connections" && m.connections.detail == nil && strings.HasPrefix(m.focus, "connection.") {
		previous := m.focus
		m.focus = "content"
		if m.connections.selected != "" {
			m.focus = "connection." + m.connections.selected
			if previous != m.focus || previousIndex != m.connections.selectedIndex {
				m.revealConnection()
			}
		}
	}
	m.reconcileConnectionDetail()
}

// A paused row identifies the lifetime to inspect, but only live samples can
// provide current counters or mark that lifetime as closed.
func (m *Model) reconcileConnectionDetail() {
	state := &m.connections
	if state.detail == nil || state.detailHistorical || state.detailGeneration != state.capture.Generation() {
		return
	}
	snapshot := m.liveConnectionSnapshot()
	if snapshot == nil {
		return
	}
	if current := findConnectionLifetime(snapshot, *state.detail); current != nil {
		copy := *current
		state.detail = &copy
		return
	}
	if entry, ok := state.capture.LiveArchive().Find(*state.detail); ok {
		state.detailHistorical = true
		state.detail = &entry.Connection
		state.detailClosedAt = entry.ClosedAt
	}
}

func (m *Model) detailActive() bool {
	return m.connections.detail != nil && !m.connections.detailHistorical && m.connections.detailGeneration == m.connections.capture.Generation() && m.connectionActive(*m.connections.detail)
}

func (m *Model) canCloseDetail() bool {
	if m.busy || m.quitting || !m.detailActive() {
		return false
	}
	c := m.connections.detail
	r, requested := m.connections.closeRequests[c.ID]
	return !requested || !r.start.Equal(c.Start)
}

func (m *Model) connectionActive(connection controller.Connection) bool {
	snapshot := m.liveConnectionSnapshot()
	return snapshot != nil && findConnectionLifetime(snapshot, connection) != nil
}

func findConnectionLifetime(snapshot *controller.ConnectionSnapshot, target controller.Connection) *controller.Connection {
	for i := range snapshot.Connections {
		row := &snapshot.Connections[i]
		if row.ID == target.ID && row.Start.Equal(target.Start) {
			return row
		}
	}
	return nil
}

func (m *Model) canCloseAllConnections() bool {
	snapshot := m.liveConnectionSnapshot()
	return !m.connections.closedView && m.connections.detail == nil && !m.busy && !m.quitting && snapshot != nil && len(snapshot.Connections) > 0
}

func (m *Model) canClearConnectionHistory() bool {
	return m.connections.closedView && !m.busy && !m.quitting && !m.connections.confirming && m.connections.detail == nil &&
		m.connections.capture.CanClearArchive()
}

func (m *Model) canPauseConnections() bool {
	return !m.busy && !m.quitting && !m.connections.confirming && m.connections.detail == nil && (m.connections.capture.Paused() || m.connectionSnapshot() != nil)
}
func (m *Model) focusConnectionSearch() tea.Cmd {
	m.connections.detail = nil
	m.connections.confirming = false
	m.connections.editing = true
	m.focus = "conn.search"
	m.scroll = 0
	return m.connections.search.Focus()
}
func (m *Model) connectionSearchKey(k tea.KeyPressMsg) tea.Cmd {
	if step, done := components.InputExit(k); done {
		m.connections.editing = false
		m.connections.search.Blur()
		m.reconcileConnections()
		if step != 0 {
			m.focus = "conn.search"
			m.cycleFocus(step)
			return nil
		}
		m.focus = "connection." + m.connections.selected
		if m.connections.selected == "" {
			m.focus = "conn.search"
		}
		m.revealConnection()
		return nil
	}
	var cmd tea.Cmd
	m.connections.search, cmd = m.connections.search.Update(k)
	m.scroll = 0
	m.reconcileConnections()
	return cmd
}
func (m *Model) connectionKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	key := k.String()
	if m.connections.confirming {
		return true, m.connectionConfirmationKey(k)
	}
	if m.connections.detail != nil {
		return true, m.connectionDetailKey(k)
	}
	switch {
	case shortcuts.ConnectionView.Matches(k):
		id := "conn.closed"
		if m.connections.closedView {
			id = "conn.active"
		}
		return true, m.connectionActivate(id)
	case shortcuts.PauseConnections.Matches(k):
		return true, m.connectionActivate("conn.pause")
	case shortcuts.Sort.Matches(k):
		return true, m.connectionActivate("conn.sort")
	case key == "S":
		return true, m.connectionActivate("conn.reverse-sort")
	case shortcuts.Search.Matches(k):
		return true, m.focusConnectionSearch()
	case shortcuts.ReviewConnection.Matches(k):
		if !m.connections.closedView {
			m.openSelectedConnection()
		}
		return true, nil
	}
	switch key {
	case "down", "j", "up", "k", "home", "end", "pgup", "pgdown":
		list := m.filteredConnections()
		if len(list) == 0 {
			switch key {
			case "home", "end", "pgup", "pgdown":
				// A short terminal may put the toolbar and empty state in
				// one scrollable document. Let the shell page through it.
				return false, nil
			}
			return true, nil
		}
		index := max(0, m.selectedConnectionIndex(list))
		delta := 1
		g := dashboardGeometry(m.dashboardOptions())
		page := max(1, g.height/connections.RowHeight(g.width))
		switch key {
		case "up", "k":
			delta = -1
		case "pgup":
			delta = -page
		case "pgdown":
			delta = page
		case "home":
			delta = -len(list)
		case "end":
			delta = len(list)
		}
		index = max(0, min(len(list)-1, index+delta))
		m.connections.selectedIndex = index
		m.connections.selected = m.connectionRowKey(list.At(index))
		m.focus = "connection." + m.connections.selected
		m.revealConnection()
		return true, nil
	}
	return false, nil
}
func (m *Model) revealConnection() {
	if m.connections.selected == "" {
		return
	}
	g := dashboardGeometry(m.dashboardOptions())
	prefix := m.connectionBodyPrefix(g.width, true)
	height := connections.RowHeight(g.width)
	hit := layout.Region{Y: len(prefix.Lines) + m.connections.selectedIndex*height, H: height}
	m.scroll = layout.RevealScroll(m.scroll, max(1, g.height), 0, hit)
}

func (m *Model) openSelectedConnection() {
	list := m.filteredConnections()
	index := m.selectedConnectionIndex(list)
	if index < 0 {
		return
	}
	c := list.At(index)
	m.connections.selectedIndex = index
	m.connections.detailViewport = nil
	m.connections.detail = &c
	m.connections.detailHistorical = m.connections.closedView
	m.connections.detailGeneration = m.connections.capture.Generation()
	m.connections.detailClosedAt = time.Time{}
	if m.connections.closedView {
		entry, _ := m.connectionClosedEntries().Find(c)
		m.connections.detailClosedAt = entry.ClosedAt
	} else {
		m.reconcileConnectionDetail()
	}
	m.hover = ""
	m.focus = "conn.back"
}

func (m *Model) selectConnectionView(id string) tea.Cmd {
	if m.connections.confirming {
		return nil
	}
	m.connections.closedView = id == "conn.closed"
	if !m.connections.sort.Allowed(m.connections.closedView) {
		m.connections.sort, m.connections.sortReversed = connections.ByNewest, false
	}
	m.connections.detail = nil
	m.connections.selected, m.connections.selectedIndex = "", 0
	m.scroll, m.focus = 0, id
	m.reconcileConnections()
	return nil
}

func (m *Model) connectionActivate(id string) tea.Cmd {
	if id != "conn.search" {
		m.connections.editing = false
		m.connections.search.Blur()
	}
	switch {
	case id == "conn.active" || id == "conn.closed":
		if m.connectionViewControl().Enabled(id) {
			return m.selectConnectionView(id)
		}
	case strings.HasPrefix(id, "connection."):
		m.connections.selected = strings.TrimPrefix(id, "connection.")
		m.openSelectedConnection()
	case id == "conn.search":
		return m.focusConnectionSearch()
	case id == "conn.reset-filter":
		m.connections.MatchOptions = components.MatchOptions{}
		return m.connectionActivate("conn.clear")
	case id == "conn.case" || id == "conn.word" || id == "conn.regex":
		if !m.busy && !m.quitting && m.connections.detail == nil && !m.connections.confirming {
			m.connections.Toggle("conn", id)
			m.scroll = 0
			m.reconcileConnections()
		}
	case id == "conn.retry":
		if !m.busy && !m.quitting && !m.runtime.pending && !m.connections.closedView && m.connections.detail == nil && !m.connections.confirming && len(m.filteredConnections()) == 0 && m.connectionsEmptyState().ActionID == id {
			return tea.Batch(m.retryRuntime(), m.refreshCoreStatus())
		}
		return nil
	case id == "conn.clear":
		m.connections.search.Reset()
		m.scroll = 0
		m.reconcileConnections()
		return m.focusConnectionSearch()
	case id == "conn.sort" || id == "conn.reverse-sort" || strings.HasPrefix(id, "conn.sort."):
		m.changeConnectionSort(id)
	case id == "conn.pause":
		if !m.canPauseConnections() {
			return nil
		}
		if m.connections.capture.Paused() {
			m.connections.capture.Resume()
		} else {
			m.connections.capture.Pause(m.runtime.snapshot, m.connectionObservedAt())
		}
		m.reconcileConnections()
		m.revealConnection()
	case id == "conn.clear-history":
		if m.canClearConnectionHistory() {
			m.connections.capture.ClearArchive()
			m.connections.selected, m.connections.selectedIndex = "", 0
			m.scroll, m.focus = 0, "conn.closed"
		}
	case id == "conn.close-all":
		if !m.connections.confirming && m.canCloseAllConnections() {
			m.connections.confirming = true
			m.hover, m.focus = "", "conn.cancel"
		}
	case id == "conn.back":
		m.connections.detail = nil
		m.connections.detailViewport = nil
		m.hover = ""
		m.focus = "connection." + m.connections.selected
		m.reconcileConnections()
		if m.connections.selected == "" {
			m.focus = "conn.active"
			if m.connections.closedView {
				m.focus = "conn.closed"
			}
		} else {
			m.revealConnection()
		}
	case id == "conn.close":
		if !m.canCloseDetail() || !m.targetVisible(id) {
			return nil
		}
		c := m.connections.detail
		id, start, source := c.ID, c.Start, m.runtime.source
		m.hover, m.focus = "", "conn.back"
		cmd := m.begin(m.tr("connections.closing"), m.tr("connections.close_requested"), func(ctx context.Context) error {
			return m.backend.CloseObservedConnection(ctx, id, start, source)
		}, notificationOperation{Key: notificationKey("connection.close", id), Context: m.tr("connections.close") + " · " + id})
		if m.connections.closeRequests == nil {
			m.connections.closeRequests = make(map[string]connectionCloseRequest)
		}
		m.connections.closeRequests[id] = connectionCloseRequest{start: start, job: m.id}
		return cmd
	case id == "conn.cancel":
		m.connections.confirming = false
		m.hover, m.focus = "", "conn.close-all"
	case id == "conn.confirm":
		if !m.connections.confirming || m.busy || !m.targetVisible(id) {
			return nil
		}
		available := m.canCloseAllConnections()
		m.connectionActivate("conn.cancel")
		if !available {
			m.prepareNotification("connections.close-all", m.tr("connections.close_all"))
			m.failure = m.tr("connections.close_all_unavailable")
			return nil
		}
		// The operation affects the live core, including connections hidden by
		// filtering or pause. Resume the live view to observe its result.
		m.connections.capture.Resume()
		source := m.runtime.source
		return m.begin(m.tr("connections.closing_all"), m.tr("connections.close_all_requested"), func(ctx context.Context) error {
			return m.backend.CloseAllConnections(ctx, source)
		}, notificationOperation{Key: "connections.close-all", Context: m.tr("connections.close_all")})
	}
	return nil
}
