package tui

import (
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func (m *Model) emptyState(width, height int, o components.EmptyStateOptions) layout.Block {
	o.Disabled = o.Disabled || m.quitting
	var dashboard dashboardOptions
	if o.ActionID != "" {
		dashboard = m.navigationOptions()
	}
	return dashboard.emptyState(width, height, o)
}

func (o dashboardOptions) emptyState(width, height int, state components.EmptyStateOptions) layout.Block {
	action := dashboardButtonOptions(state.ActionID, o, false, state.Surface)
	action.Disabled = o.Busy
	return components.EmptyState(width, height, state, action)
}

func (m *Model) initialSnapshotState() components.EmptyStateOptions {
	if m.busy && (m.job == "refresh" || m.snapshotReadError == nil) {
		return components.EmptyStateOptions{Title: m.tr("empty.loading")}
	}
	detail := m.failure
	if m.snapshotReadError != nil {
		detail = m.localizeError(m.snapshotReadError)
	}
	return components.EmptyStateOptions{Title: m.tr("empty.read_failed"), Detail: detail, Error: true,
		ActionID: "snapshot.retry", ActionLabel: m.tr("empty.retry"), ActionKind: components.ButtonPrimary, Disabled: m.quitting}
}

func (m *Model) coreEmptyState() (components.EmptyStateOptions, bool) {
	if !m.snapshotReady {
		return m.initialSnapshotState(), true
	}
	state, label := m.corePageState()
	if state == "" {
		return components.EmptyStateOptions{}, false
	}
	o := components.EmptyStateOptions{Title: label}
	switch state {
	case "uninstalled", "stopped", "failed":
		if state == "failed" {
			o.Error = true
		} else if m.livePage() {
			o.Detail = m.tr(m.page + ".core_idle")
		}
		o.ActionID, o.ActionLabel = m.corePageAction()
	case "unsupported":
		o.Detail = corestatus.InstallIssue(m.snapshot, m.locale)
		if o.Detail == "" {
			o.Detail = m.tr("diagnostic.service.platform")
		}
	case "unavailable":
		o.Title, o.Error = m.tr("empty.service_unavailable"), true
		o.Detail = label
		if m.snapshot.ServiceError != "" {
			o.Detail = m.locale.Diagnostic(m.snapshot.ServiceError, m.snapshot.ServiceDiagnostic)
		}
		o.ActionID, o.ActionLabel = "snapshot.retry", m.tr("empty.retry")
		o.ActionKind, o.InlineAction, o.Disabled = components.ButtonPrimary, true, m.statusCancel != nil
	}
	return o, true
}
