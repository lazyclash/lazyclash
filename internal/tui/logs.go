package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type deferredLogHandshake struct {
	instance               uint64
	source                 app.ConfigSource
	snapshotAt, observedAt time.Time
	connected              bool
}

// A foreground snapshot can overtake the first status of a new instance.
// A quiet socket sends its handshake just once. Remember only that signal
// until a newer heartbeat confirms the same process and configuration.
func (m *Model) confirmDeferredLogHandshake(e app.RuntimeEvent) bool {
	p := &m.runtime.logHandshake
	if e.Instance < m.runtime.instance || e.Instance < p.instance {
		return false
	}
	if e.Instance == m.runtime.instance {
		if p.instance == 0 {
			return false
		}
		// Once the instance is current, the log reader reports its own
		// state directly. Never replay a handshake over a later failure.
		if e.Source == app.RuntimeLogs {
			*p = deferredLogHandshake{}
			return false
		}
	}
	if e.Source != app.RuntimeStatus && (e.Source != app.RuntimeLogs || !e.Connected && e.Err == nil) {
		return false
	}
	s := &m.snapshot
	if e.Source == app.RuntimeStatus && e.Err != nil || e.Log != nil || e.ObservedAt.IsZero() ||
		!m.snapshotReady || m.snapshotStale || !s.Installed || s.ServiceError != "" ||
		s.Source.Installation == "" || s.Source.Started == 0 || s.Source != e.ConfigSource() || !sameRuntimeConfiguration(&e.Snapshot, s) {
		*p = deferredLogHandshake{}
		return false
	}
	same := p.instance == e.Instance && p.snapshotAt == s.ServiceObservedAt && p.source == s.Source
	if e.Source == app.RuntimeStatus && e.Instance > m.runtime.instance && e.ObservedAt.Before(s.ServiceObservedAt) {
		if !same {
			*p = deferredLogHandshake{instance: e.Instance, source: s.Source, snapshotAt: s.ServiceObservedAt}
		}
		return false
	}
	if !same {
		*p = deferredLogHandshake{}
		return false
	}
	if e.Source == app.RuntimeLogs {
		// The log reader can fail and retry before the next inspection
		// finishes. Only a later handshake can supersede a failure.
		if e.ObservedAt.After(p.observedAt) {
			p.observedAt = e.ObservedAt
			p.connected = e.Err == nil && e.ObservedAt.After(p.snapshotAt)
		} else if e.Err != nil {
			*p = deferredLogHandshake{}
		}
		return false
	}
	// A heartbeat is dated at the start of the check. It may establish
	// the instance while still being too early to confirm the handshake.
	if !e.ObservedAt.After(p.observedAt) {
		return false
	}
	confirmed := p.connected
	*p = deferredLogHandshake{}
	return confirmed
}

func (m *Model) logControls() logs.Controls {
	return logs.Controls{ControlState: m.searchControls(), Locale: m.locale,
		LevelOpen: m.menu.SelectOpen(logs.LevelID), Busy: m.busy}
}

func (m *Model) logStreamAvailable() bool {
	state, _ := m.corePageState()
	return m.snapshotReady && state == "" && m.runtime.active
}

func (m *Model) logContext(width int) logs.ViewOptions {
	o := m.layoutOptions()
	state, label := m.corePageState()
	empty, _ := m.coreEmptyState()
	v := logs.ViewOptions{
		Controls: m.logControls(), Width: width, Height: dashboardGeometry(o).Height, ToolbarPinned: o.BodyTopRows > 0,
		CoreIdle: m.coreListIdle(), CoreState: state, CoreLabel: label, CoreEmpty: empty, StreamAvailable: m.logStreamAvailable(),
	}
	if m.snapshot.ServiceError != "" {
		v.ServiceFailure = m.locale.Diagnostic(m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic)
	}
	s := &m.runtime.snapshot
	if (s.State == "unavailable" || s.State == "unsupported") && s.Error != "" {
		v.RuntimeFailure = m.locale.Diagnostic(s.Error, s.Diagnostic)
	}
	return v
}

func (m *Model) logViewport() logs.ViewOptions {
	return m.logContext(m.viewport().Width)
}

func (m *Model) logsActivate(id string) tea.Cmd {
	return m.applyLogs(m.logs.Activate(id, m.logViewport()))
}

func (m *Model) applyLogs(result logs.Result) tea.Cmd {
	if result.ResetScroll {
		m.scroll = 0
	}
	if result.Focus != "" {
		m.focus = result.Focus
	}
	if result.MoveFocus != 0 {
		m.cycleFocus(result.MoveFocus)
	}
	switch result.Request {
	case logs.OpenLevels:
		m.openPageSelectionMenu("logs", logs.LevelID, m.logs.LevelSelect(m.locale))
	case logs.RetryStream:
		return tea.Batch(result.Cmd, m.retryRuntime(), m.refreshCoreStatus())
	}
	return result.Cmd
}

// Keep the closed menu's anchor until its result has been delivered.
func (m *Model) ownsLogMenu() bool { return m.menu.Anchor().ID == logs.LevelID }

func (m *Model) reconcileLogsLevelMenu() {
	if !m.menu.IsOpen() || !m.pageSelectionMenuAvailable("logs") {
		m.logsLevelMenuResult(widget.MenuResult{Closed: true})
		return
	}
	m.logs.LevelSelect(m.locale).Sync(&m.menu)
}

func (m *Model) logsLevelMenuResult(result widget.MenuResult) tea.Cmd {
	if !result.Closed {
		return nil
	}
	available := m.pageSelectionMenuAvailable("logs")
	m.menu, m.hover = widget.Menu{}, ""
	if m.page == "logs" {
		m.focus = logs.LevelID
	}
	if available && result.Action != "" {
		return m.applyLogs(m.logs.SelectLevel(result.Action, m.focus))
	}
	return nil
}
