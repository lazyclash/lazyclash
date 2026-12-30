package tui

import (
	"context"
	"errors"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/profile"
	"github.com/nelvko/lazyclash/internal/termtext"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
)

type resultMsg struct {
	id          uint64
	snapshot    app.Snapshot
	hasSnapshot bool
	snapshotErr error
	// actionSucceeded tracks the mutation separately from the following read.
	// A refresh failure must not leave a committed creation ready to submit again.
	actionSucceeded bool
	// A rejected import or a change observed outside the settings
	// snapshot can finish without reading or invalidating it.
	keepSnapshot      bool
	ipv6Review        *ipv6Review
	failedTUN         *rejectedTUNSettings
	savedProfile      *app.ProfileSaveResult
	completedImport   *app.ProfileSaveResult
	previousProfile   string
	err               error
	success           string
	transient         bool
	standaloneFailure bool // The summary identifies the failure without an operation label.
}

func (m *Model) snapshotCmd(id uint64, ctx context.Context, initial bool) tea.Cmd {
	read := m.dashboardSnapshot()
	var preferencesErr error
	if initial {
		preferencesErr = m.initialPreferencesErr
	}
	return func() tea.Msg {
		s, err := read(ctx)
		return resultMsg{id: id, snapshot: s, hasSnapshot: err == nil, snapshotErr: err, err: errors.Join(preferencesErr, err), success: "State refreshed", transient: true}
	}
}

func (m *Model) newJob(kind string, operations ...notificationOperation) context.Context {
	if kind == "install" || kind == "ports-apply" || len(operations) > 0 &&
		(strings.HasPrefix(operations[0].Key, "service.") || strings.HasPrefix(operations[0].Key, "mode.")) {
		m.proxies.StopTests()
	}
	m.rules.Stop()
	m.providers.Stop()
	m.stopCoreStatus()
	if m.cancelActionRefresh != nil {
		m.cancelActionRefresh()
		m.cancelActionRefresh = nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.id++
	m.opCtx, m.cancel = context.WithCancel(m.ctx)
	m.opCtx, m.validationProgress = mihomo.TrackValidation(m.opCtx)
	m.busy = true
	m.job = kind
	op := notificationOperation{Key: kind}
	if len(operations) > 0 {
		op = operations[0]
	}
	m.profileDialogs.sourceProgress = nil
	if op.profileImport {
		m.opCtx, m.profileDialogs.sourceProgress = profile.TrackSource(m.opCtx)
	}
	// An automatic wizard phase gets its own cancellable request but keeps
	// the foreground notification of the user action that started the chain.
	if op.ID == 0 || op.ID != m.notification.operation.ID {
		m.spinner = spinner.New(spinner.WithSpinner(spinner.MiniDot))
		m.startNotification(op)
	}
	m.failure = ""
	m.messageTransient = false
	m.messageInformational = false
	return m.opCtx
}

func (m *Model) validationDownload() download.Progress {
	if m.busy && m.validationProgress != nil && m.opCtx.Err() == nil {
		return m.validationProgress()
	}
	return download.Progress{}
}

// Keep the job's original label intact for subsequent validation,
// publication and cancellation.
func (m *Model) progressLabel(label string) string {
	p := m.validationDownload()
	if p.Detail == "" {
		return label
	}
	label = m.tr("profiles.validation_download", p.Detail)
	if p.Sample || p.Downloaded > 0 {
		label += "  " + termtext.Bytes(p.Downloaded)
		if p.Total > 0 {
			label += " / " + termtext.Bytes(p.Total)
		}
		label += "  " + termtext.Rate(int64(p.BytesPerSecond))
	}
	return label
}

func (m *Model) abortLookup() {
	for _, item := range m.notification.Items {
		if item.Operation == m.notification.operation.ID && item.Kind == "working" {
			m.dismissNotificationID(item.ID)
			break
		}
	}
	m.message, m.failure = "", ""
	if m.cancel != nil {
		m.cancel()
	}
	m.id++
	m.busy = false
	m.job = ""
	m.wizard.InstallRequested = false
}

func (m *Model) refresh() tea.Cmd {
	ctx := m.newJob("refresh")
	m.message = m.tr("model.refreshing")
	return tea.Batch(m.snapshotCmd(m.id, ctx, false), m.spinner.Tick)
}

func (m *Model) begin(label, success string, work func(context.Context) error, operations ...notificationOperation) tea.Cmd {
	return m.beginResult(label, func(ctx context.Context) (string, error) {
		if err := work(ctx); err != nil {
			return "", err
		}
		return success, nil
	}, operations...)
}

// work may return both a user-facing summary and an error for partial commits.
func (m *Model) beginResult(label string, work func(context.Context) (string, error), operations ...notificationOperation) tea.Cmd {
	return m.beginAction(label, func(ctx context.Context) resultMsg {
		summary, err := work(ctx)
		return resultMsg{success: summary, err: err}
	}, operations...)
}

// Check before newJob cancels any pending status read. Only actions
// that do not change snapshot fields can rely on the live watcher.
func (m *Model) hasWatchedSnapshot() bool {
	return m.runtime.active && m.snapshotReady && !m.listsStale() && m.statusCancel == nil
}

func (m *Model) beginAction(label string, work func(context.Context) resultMsg, operations ...notificationOperation) tea.Cmd {
	if len(operations) == 0 {
		operations = []notificationOperation{{Key: "action", Context: label}}
	}
	ctx := m.newJob("action", operations...)
	// A cancelled write can still commit. Keep its dashboard read alive
	// on ordinary cancellation, but let shutdown interrupt that read
	// independently of the writer's own confirmation and cleanup.
	refresh, stop := context.WithCancel(context.WithoutCancel(ctx))
	m.cancelActionRefresh = stop
	id := m.id
	read := m.dashboardSnapshot()
	previousProfile := m.snapshot.Applied
	timeout := stateRefreshTimeout
	if operations[0].nodeReadback != nil || strings.HasPrefix(operations[0].Key, "system-proxy:") {
		timeout = m.verifiedRefreshTimeout()
	}
	m.message = label
	action := func(ctx context.Context) tea.Msg {
		defer stop()
		result := work(ctx)
		result.id, result.previousProfile = id, previousProfile
		result.actionSucceeded = result.err == nil && result.ipv6Review == nil
		if result.keepSnapshot || refresh.Err() != nil {
			return result
		}
		if result.savedProfile != nil {
			// The receipt contains the committed card. Publish it before activation
			// or a full state refresh can hold up the import feedback.
			return result
		}
		check, cancel := context.WithTimeout(refresh, timeout)
		defer cancel()
		snapshot, err := read(check)
		if err != nil && refresh.Err() != nil {
			return result
		}
		result.snapshot, result.snapshotErr = snapshot, err
		result.hasSnapshot = result.snapshotErr == nil
		if result.snapshotErr != nil {
			result.err = errors.Join(result.err, diag.New("diagnostic.refresh_state", "refresh current state: %w", result.snapshotErr))
		}
		return result
	}
	run := func() tea.Msg { return action(ctx) }
	switch operations[0].Key {
	case "tun", "tun-auth", "core.remove":
		run = withPermissionTerminal(ctx, action)
	}
	return tea.Batch(run, m.spinner.Tick)
}

func (m *Model) cancelTask(quit bool) {
	if m.wizard.ReadingStatus() && m.job == "install" {
		m.quitting = m.quitting || quit
		return
	}
	m.providers.Stop()
	m.rules.Stop()
	if quit {
		m.proxies.CloseTests()
		m.stopRuntime()
		if m.cancelActionRefresh != nil {
			m.cancelActionRefresh()
		}
	}
	m.stopCoreStatus()
	if m.cancel != nil {
		m.cancel()
	}
	m.quitting = m.quitting || quit
	m.wizard.InstallRequested = false
	m.message = m.tr("model.canceling")
	if m.job == "install" {
		m.wizard.Cancelling = true
		m.wizard.Progress.Detail = "Waiting for safe cleanup before leaving"
	}
	if m.network.Open {
		m.network.Cancelling = true
	}
}

func (m *Model) acceptActionResult(v resultMsg) (tea.Cmd, bool) {
	m.connections.FinishClose(v.id, v.actionSucceeded)
	if v.id != m.id || !m.busy && (v.ipv6Review != nil || v.failedTUN != nil || v.savedProfile != nil || m.notification.operation.profileImport) {
		return nil, true
	}
	m.cancelActionRefresh = nil
	if v.id == 1 {
		m.arrival.loaded = true
		if v.err != nil {
			m.arrival.phase = arrivalOff
		}
	}
	startCancelled := m.opCtx != nil && m.opCtx.Err() != nil
	if v.failedTUN != nil && (startCancelled || m.job != "action" || m.notification.operation.Key != "tun-settings" ||
		!m.snapshot.Installed || m.listsStale() || m.snapshot.TUNReview() != v.failedTUN.review) {
		v.failedTUN = nil
	}
	if v.snapshotErr != nil && (!m.snapshotReady || m.listsStale() || m.notification.operation.Key != "refresh") {
		m.listRefreshFailed(v.snapshotErr)
	}
	if m.cancel != nil {
		m.cancel()
	}
	switchID := m.notification.operation.Key
	switch switchID {
	case "terminal-proxy":
		switchID = "terminal.toggle"
	case "system-proxy:enable", "system-proxy:disable":
		switchID = "system.toggle"
	case "tun":
		switchID = "tun.toggle"
	}
	var wasOn, watchSwitch bool
	if m.busy && m.job == "action" && v.hasSnapshot {
		wasOn, watchSwitch = m.observedPageSwitch(switchID)
	}
	m.busy = false
	m.job = ""
	if m.proxies.PendingGroup != "" && !v.hasSnapshot {
		v.success = ""
	}
	if m.proxies.PendingGroup != "" && v.hasSnapshot && v.snapshot.Groups == nil {
		if issue, ok := errors.AsType[*diag.Error](v.err); ok &&
			(issue.Code == "diagnostic.api.selectConfirm" || issue.Code == "diagnostic.api.selectUncertain") {
			m.overview.NodeUnconfirmed(&m.snapshot, m.proxies.PendingGroup)
		}
	}
	if v.actionSucceeded && v.err == nil && v.hasSnapshot {
		switch {
		case m.proxies.PendingGroup != "" && v.snapshot.Groups == nil:
			m.overview.NodeSelected(m.proxies.PendingGroup, m.proxies.PendingNode)
		case switchID == overview.ReapplyModeID || strings.HasPrefix(switchID, "mode.") && (v.snapshot.Mode.Actual == "" || v.snapshot.Mode.Error != ""):
			m.overview.ModeApplied(v.snapshot.Mode.Desired)
		}
		v.success, m.notification.warning = m.controlCompletion(v)
		// Control warnings require activation or an unconfirmed state to be checked.
		m.notification.requiresAction = m.notification.warning
	}
	m.proxies.PendingGroup, m.proxies.PendingNode = "", ""
	if v.hasSnapshot {
		m.adoptSnapshot(v.snapshot)
		// Even a failed write can publish a change. Compare the observations
		// after merging newer runtime data, independently of the write error.
		if watchSwitch {
			if on, known := m.observedPageSwitch(switchID); known && on != wasOn {
				m.animateSwitch(switchID, on)
			}
		}
	}
	m.finishProfileInput(v)
	if v.err != nil && !v.hasSnapshot && !v.keepSnapshot && m.notification.operation.Key != "refresh" && m.snapshotReady {
		m.markOperationStateUnknown()
	}
	m.actionFeedback(v)
	if v.ipv6Review != nil {
		m.reviewIPv6Switch(v.ipv6Review, startCancelled)
	}
	if v.failedTUN != nil {
		m.restoreRejectedTUNSettings(v)
	}
	if !m.handleStartPortResult(v, startCancelled) {
		m.finishInstallStart(v)

	}
	if !startCancelled && v.err == nil && v.actionSucceeded && v.hasSnapshot && m.notification.operation.Key == "terminal-proxy" {
		m.offerTerminalActivation()
	}
	if m.quitting && !m.keyHints.pending {
		return tea.Quit, true
	}
	if v.savedProfile != nil {
		return m.finishProfileSave(*v.savedProfile, startCancelled), false
	}
	if m.numberSave != nil {
		return m.finishCoreNumber(v), false
	}
	return nil, false
}

func (m *Model) finishJob(id uint64) bool {
	if id != m.id {
		return false
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.busy, m.job = false, ""
	return true
}

// Format a result independently of job ownership, input forms and navigation.
func (m *Model) actionFeedback(v resultMsg) {
	m.messageInformational = false
	if v.err != nil {
		m.notification.details = m.locale.Error(v.err)
		m.notification.operation.standaloneFailure = v.standaloneFailure
		m.notification.critical = diag.RequiresAttention(v.err)
		m.failure, m.notification.reasonOnPage = m.actionFailure(v)
		m.message = m.tr("model.failed")
		if v.success != "" && !v.transient {
			// The mutation may have committed even when the subsequent observation failed.
			m.message = v.success
			if v.actionSucceeded {
				combined := v.success + " · " + m.failure
				if ansi.StringWidth(combined) <= 200 {
					m.failure = combined
				} else {
					m.failure = m.tr("feedback.refresh_failed", v.success)
				}
			} else {
				m.failure = v.success
			}
		}
		// A service can cancel one update independently. Keep failures
		// already counted by the batch even if every cause is cancellation.
		if !v.standaloneFailure && diag.CancellationOnly(v.err) {
			m.message = m.tr("model.canceled")
			m.messageInformational = true
			if !v.transient && v.success != "" {
				m.message += " · " + v.success
				// Update all commits each profile independently. Keep its
				// summary visible when only the remaining work was canceled.
				m.messageInformational = m.notification.operation.Key != "profile.refresh-all"
			}
			m.failure = ""
		}
	} else {
		m.message = v.success
		m.messageTransient = v.transient
		m.failure = ""
	}
	m.finishProfileSelection(v)
	m.finishImportFailure(v)
}
