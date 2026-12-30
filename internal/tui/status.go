package tui

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

type coreStatusMsg struct {
	generation uint64
	snapshot   app.Snapshot
	err        error
}

// Capture the last displayed source before starting the command. A zero
// source requests rules with the first dashboard, even on another page.
func (m *Model) dashboardSnapshot() func(context.Context) (app.Snapshot, error) {
	reader, ok := m.backend.(interface {
		SnapshotWithInitialRules(context.Context, app.ConfigSource) (app.Snapshot, error)
	})
	if !ok {
		return m.backend.Snapshot
	}
	previous := m.snapshot.Source
	return func(ctx context.Context) (app.Snapshot, error) {
		return reader.SnapshotWithInitialRules(ctx, previous)
	}
}

func (m *Model) stopCoreStatus() {
	if m.statusCancel != nil {
		// A foreground job may not return a full snapshot (e.g. a preview).
		// Resume a required read once that job has left the foreground.
		if m.listsStale() {
			m.runtime.refreshNeeded = true
		}
		m.statusCancel()
		m.statusCancel = nil
	}
	m.statusGeneration++
}

// A mutation can finish after a snapshot has started reading the directory.
// Let that read finish and ask syncRuntime for one observation after it.
func (m *Model) requestCoreRefresh() tea.Cmd {
	if m.statusCancel != nil {
		m.runtime.refreshNeeded = true
		return nil
	}
	return m.refreshCoreStatus()
}

// Status recovery, node selection and desktop proxy readback can require
// two local checks and queue behind a poll. Bound each allowance separately.
// Controller latency and lock contention do not increase the budget.
func (m *Model) verifiedRefreshTimeout() time.Duration {
	check := m.snapshot.LocalVerification
	if check <= time.Second {
		return stateRefreshTimeout
	}
	return stateRefreshTimeout + 3*min(check, stateRefreshTimeout)
}

// A failed log stream does not establish whether the process stopped. Read the
// shared snapshot without turning a background check into a blocking UI job.
func (m *Model) refreshCoreStatus() tea.Cmd {
	if m.busy {
		m.runtime.refreshNeeded = true
		return nil
	}
	m.stopCoreStatus()
	m.runtime.refreshNeeded = false
	ctx, cancel := context.WithTimeout(m.ctx, m.verifiedRefreshTimeout())
	m.statusCancel = cancel
	id, read := m.statusGeneration, m.dashboardSnapshot()
	return func() tea.Msg {
		defer cancel()
		s, err := read(ctx)
		return coreStatusMsg{generation: id, snapshot: s, err: err}
	}
}

func (m *Model) observeCoreState(state string) tea.Cmd {
	// API events can arrive after a process exits. Only an application snapshot
	// may replace systemd state; keep at most one such observation in flight.
	if m.statusCancel != nil {
		return nil
	}
	switch state {
	case "stopped":
		clearRuntimeLists(&m.snapshot)
		if m.snapshot.Service.Active || m.snapshot.Service.State != "inactive" || m.snapshot.ServiceError != "" {
			return m.refreshCoreStatus()
		}
	case "uninstalled":
		clearRuntimeLists(&m.snapshot)
		if m.snapshot.Installed {
			return m.refreshCoreStatus()
		}
	case "ready":
		if !m.snapshot.Service.Active || m.snapshot.ServiceError != "" {
			return m.refreshCoreStatus()
		}
	}
	return nil
}

func sameRuntimeProcess(runtime *app.RuntimeSnapshot, observed *app.Snapshot) bool {
	current, previous := runtime.Service, observed.Service
	return runtime.State == "ready" && previous.Active && current.PID > 0 && current.PID == previous.PID &&
		current.StartTimestampMonotonic == previous.StartTimestampMonotonic && current.Restarts == previous.Restarts
}

func sameRuntimeConfiguration(runtime *app.RuntimeSnapshot, observed *app.Snapshot) bool {
	return runtime.Service.Active && sameRuntimeProcess(runtime, observed) &&
		runtime.Generation != "" && runtime.Generation == observed.Generation
}

func clearTerminalListener(s *app.Snapshot) {
	s.TerminalPort, s.TerminalPortIssue, s.TerminalAuthRequired = 0, 0, false
}

func clearListenerObservations(s *app.Snapshot) {
	clearTerminalListener(s)
	s.TUNActual, s.TUNError = nil, ""
	s.TUNDiagnostic = nil
	s.TUNRuntime, s.TUNIPv4Only = mihomo.TUNConfig{}, false
	// A stopped instance can still report a foreign owner from the registry.
	// Only discard owner and route checks tied to a running core.
	if s.Service.Active {
		s.TUNOwner = nil
		s.TUNOccupied, s.TUNNetworkError = false, false
	}
}

// A heartbeat identifies the process. A hot reload can change the mixed
// listener, authentication and native TUN without changing the PID. Reuse
// observations only for the process and generation that were verified.
func reconcileRuntime(runtime *app.RuntimeSnapshot, observed *app.Snapshot) {
	if runtime.RunningVersion == "" && sameRuntimeProcess(runtime, observed) {
		runtime.RunningVersion = observed.RunningVersion
	}
	if !sameRuntimeConfiguration(runtime, observed) {
		clearListenerObservations(observed)
	}
}

func (m *Model) hasNewerRuntime(s *app.Snapshot) bool {
	return !s.ServiceObservedAt.IsZero() && m.runtime.observed[app.RuntimeStatus].After(s.ServiceObservedAt)
}

// A full settings/profile read can finish after a newer live ownership check.
// Merge that newer process observation while keeping the read's profile data.
func (m *Model) adoptSnapshot(snapshot app.Snapshot) {
	initialRules := snapshot.InitialRules
	snapshot.InitialRules = nil
	wasStale := m.listsStale()
	obsolete := m.runtime.listsObsolete(&snapshot)
	if !obsolete {
		m.resolveNotificationIssue(savedProfileObservationKey)
	}
	var searchFocus pageViewState
	if m.page == "proxies" && m.proxies.SearchReturn != nil {
		// The temporary result list does not update the remembered page focus.
		frame := m.proxyFrame()
		frame.Focus = *m.dialogFocus()
		searchFocus = proxyPageView(frame.FocusIdentity())
	}
	if m.hasNewerRuntime(&snapshot) {
		runtime := &m.runtime.snapshot
		reconcileRuntime(runtime, &snapshot)
		if runtime.Service.State != "" {
			snapshot.Service = runtime.Service
			snapshot.ServiceError, snapshot.ServiceDiagnostic = "", nil
		} else if runtime.State == "unavailable" || runtime.State == "unsupported" {
			snapshot.ServiceError, snapshot.ServiceDiagnostic = runtime.Error, runtime.Diagnostic
		}
		snapshot.ServiceObservedAt = m.runtime.observed[app.RuntimeStatus]
		snapshot.RunningVersion = runtime.RunningVersion
		if runtime.State == "ready" || runtime.State == "stopped" {
			snapshot.Installed = true
		}
		if runtime.State == "stopped" || runtime.State == "uninstalled" {
			clearRuntimeLists(&snapshot)
		}
		if runtime.State == "uninstalled" {
			snapshot.Installed, snapshot.ConfigReady = false, false
		}
	}
	if obsolete {
		clearRuntimeLists(&snapshot)
	}
	m.overview.ObserveRoute(snapshot)
	view := m.proxyFrame().ObserveDirectory(&snapshot)
	m.refreshClickDirectory(&snapshot)
	m.reconcileProfileNotices(&snapshot)
	m.snapshot, m.snapshotReady, m.snapshotStale = snapshot, true, obsolete && m.snapshotStale
	if m.settings.Number.ID != "" {
		if _, _, editable := settings.NumberSetting(m.settings.Number.ID, snapshot.CoreSettings); !editable || !snapshot.Installed {
			m.settings.Number = settings.NumberEditor{}
		}
	}
	if view != nil {
		if m.pageViews == nil {
			m.pageViews = make(map[string]pageViewState)
		}
		m.pageViews["proxies"] = proxyPageView(*view)
		if m.page == "proxies" {
			m.scroll = view.Scroll
			if m.focus == "content" || m.focus == "proxies.retry" || m.focus == "snapshot.retry" {
				m.focus = cmp.Or(m.proxyFrame().RestoreFocus(*view), "content")
			}
		}
	}
	m.reconcileRuntimeLists(obsolete, wasStale)
	if !m.listsStale() && m.rules.Observe(rules.SourceOf(m.snapshot), initialRules) {
		m.reconcileRuleRead()
	}
	if d := m.profilesUI.Drag; d.Active() && !slices.Equal(d.Order, profileview.IDs(m.snapshot.Profiles)) {
		m.cancelProfileDrag()
	}
	if searchFocus.group != "" {
		*m.dialogFocus() = cmp.Or(m.restoredContentFocus(searchFocus), "content")
	}
	m.syncNetworkActionFocus()
	if !m.runtime.active || !snapshot.ServiceObservedAt.IsZero() {
		m.runtime.history.ObserveSnapshot(snapshot)
	}
}

func (m *Model) acceptCoreStatus(v coreStatusMsg) {
	if v.generation == m.statusGeneration {
		if m.statusCancel != nil {
			m.statusCancel()
			m.statusCancel = nil
		}
		if v.err == nil {
			if at := v.snapshot.ServiceObservedAt; !at.IsZero() && at.Before(m.snapshot.ServiceObservedAt) {
				if m.listsStale() {
					m.runtime.refreshNeeded = true
				}
				return
			}
			m.profileRefreshPending = false
			m.adoptSnapshot(v.snapshot)
		} else if !errors.Is(v.err, context.Canceled) {
			m.profileRefreshPending = false
			clearListenerObservations(&m.snapshot)
			if m.listsStale() {
				m.listRefreshFailed(v.err)
			} else {
				m.snapshot.ServiceError = "Service status unavailable; refresh or check doctor"
			}
		}
	}
}
