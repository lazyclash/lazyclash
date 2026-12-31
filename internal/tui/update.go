package tui

import (
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/notice"
	"github.com/nelvko/lazyclash/internal/tui/internal/terminal"
	"github.com/nelvko/lazyclash/internal/tui/pages/about"
	"github.com/nelvko/lazyclash/internal/tui/pages/connections"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	"github.com/nelvko/lazyclash/internal/tui/pages/overview"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	"github.com/nelvko/lazyclash/internal/tui/pages/rules"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
	"github.com/nelvko/lazyclash/internal/tui/panels/providers"
)

// Foreground preferences use the active job. Key hints can save concurrently
// and track their own generation.
type preferenceSaved interface {
	preferenceJobID() uint64
	applyPreference(*Model) tea.Cmd
}

// Each event gets a fresh snapshot, so a command can keep reading the old one.
// Returning its address avoids copying all the page controls a second time
// into the tea.Model interface on every mouse movement and terminal reply.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.dispatch(msg)
	return &m, cmd
}

func (m *Model) quittingSelection() bool {
	return m.quitting && m.busy && m.notification.operation.nodeReadback != nil && !m.keyHints.pending
}

func (m *Model) dispatch(msg tea.Msg) tea.Cmd {
	// Quit is an asynchronous command. The release of q, a heartbeat or
	// a queued pointer event can still arrive first and flush an entire
	// unseen screen. Leave input draining to the terminal filter. A job
	// or preference save that is still shutting down must keep updating.
	if m.quitting && !m.busy && !m.keyHints.pending {
		return nil
	}
	if m.quittingSelection() {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.KeyReleaseMsg, tea.MouseMsg, tea.PasteMsg:
			return nil
		}
	}
	// Ordinary key releases do not change the dashboard. Keep pending
	// wheel frames and clipboard requests intact. About owns its input,
	// and unpublished feedback still needs the normal reconciliation.
	if _, released := msg.(tea.KeyReleaseMsg); released && m.about == nil && !m.ctrlQuit.waiting &&
		m.notificationSource() == m.notification.source {
		return m.syncNotificationTimers(time.Now())
	}
	if tick, ok := msg.(controlTick); ok {
		if tick.due.IsZero() || tick.due != m.controlMotion.due {
			return nil
		}
		return m.controlMotion.next(tick.at)
	}
	switch v := msg.(type) {
	case *openingTick:
		images, cmd := m.finishOpening(v)
		if images == nil {
			return cmd
		}
		msg = *images
	case tea.ImageSupportMsg:
		if cmd, held := m.holdOpening(&v); held {
			return cmd
		}
	case uv.KittyGraphicsEvent, uv.CellSizeEvent, uv.PixelSizeEvent, tea.TerminalVersionMsg:
		// Bubble Tea supplies the negotiated size in ImageSupportMsg.
		if m.openingPaint.tick != nil && m.page == "overview" && m.inputLayer() == layerPage {
			return nil
		}
	}
	if tick, ok := msg.(*wheelFrame); ok {
		return m.finishWheel(tick)
	}
	if id, ok := msg.(terminal.ScrollRefreshMsg); ok {
		if h := m.proxyScroll; h != nil && h.last == uint64(id) && m.wheelFrame == nil && !m.quitting {
			retry := h.retryFrame == h.last
			m.rememberProxyScroll()
			if retry {
				h.retryFrame = h.last
			}
		}
		return nil
	}
	if h := m.proxyScroll; h != nil && m.wheelFrame == nil && m.outputPace.ScrollDisplayed(h.last) {
		m.clearProxyScroll()
	}
	prior := m.outputPace.TrackInput(msg)
	if motion, ok := msg.(tea.MouseMotionMsg); ok && m.wheelFrame != nil && m.queueWheelHover(motion) {
		return nil
	}
	if k, ok := msg.(tea.MouseClickMsg); ok && k.Button == tea.MouseLeft && !prior &&
		m.proxyScroll != nil && !m.proxyScrollClick(k) {
		m.flushWheel()
		return m.proxyScrollMiss(k)
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && m.trackMemberScroll() {
		if wait := m.wheelDelay(false); (wait > 0 || m.wheelFrame != nil) && m.menu.StepWheel(wheel) {
			paint := m.holdProxyFrame(wait)
			m.wheelFrame.moved = false
			return paint
		}
	}
	paint := m.scheduleWheel(msg)
	if m.proxyClick != nil {
		if !prior {
			m.proxyClick = nil
		} else if click, ok := msg.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft {
			press, allowed := m.proxyResizeClick(click)
			if !allowed {
				return paint
			}
			msg = press
		}
	}

	// Navigation and the ensuing paint share one list, including on early
	// returns. A later event may reuse the same backing array and timestamp.
	if m.page == "connections" {
		m.connections.Frame = &connections.Frame{}
	}
	previous, page, form, layer, hover := m.painted, m.page, m.form, m.inputLayer(), m.hover
	var beforeInput *proxyClickView
	if m.proxyScroll != nil || m.trackProxyScroll() {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg:
			beforeInput = m.proxyClickLayout()
		case resultMsg, coreStatusMsg, profileCheckDone, wizardMsg, customizationResult, networkMsg:
			// A background snapshot can exchange the members at two
			// indexes without moving a single hit region. A recovery
			// can also replace an empty, unverified grid.
			if m.proxyScroll != nil || len(m.snapshot.Groups) != 0 || m.listsStale() {
				beforeInput = m.proxyClickLayout()
			}
		}
	}
	focus := m.focus
	cmd := m.update(msg)
	m.finishProxyInput(beforeInput, beforeInput != nil && m.focus != focus && m.proxyScrollStep(msg))
	m.connections.Frame = nil
	sameLayer := m.page == page && m.form == form && m.inputLayer() == layer
	if feedback := m.syncControlMotion(msg, previous, sameLayer, m.hover != hover); feedback != nil {
		cmd = tea.Batch(cmd, feedback)
	}
	if paint != nil {
		cmd = tea.Batch(cmd, paint)
	}
	return cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	// The release belongs to the click that started saving. All other
	// updates, including resizes and cancellation, can publish a new view.
	if _, released := msg.(tea.MouseReleaseMsg); !released {
		m.setupLanguageFrame = nil
	}
	if result, ok := msg.(network.DNSResult); ok {
		if m.network.AcceptDNS(result, m.dnsProbeSource()) {
			m.layout()
		}
		return nil
	}
	if _, tick := msg.(about.Tick); tick || m.about != nil {
		if handled, cmd := m.updateAbout(msg); handled {
			return cmd
		}
	}
	if m.arrival.phase == arrivalPending {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.BlurMsg, tea.PasteMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
			m.arrival.phase = arrivalOff
		}
	}
	if tick, ok := msg.(profileCheckTick); ok {
		return m.tickProfileChecks(tick)
	}
	if tick, ok := msg.(switchTick); ok {
		return m.advanceSwitchMotion(tick)
	}
	if batch, ok := msg.(runtimeResultMsg); ok && m.backgroundLogBatch(batch) {
		next := m.acceptRuntime(batch)
		return tea.Batch(next, m.syncNotificationTimers(time.Now()))
	}
	m.profileDialogs.detachEditors()
	// Handle Ctrl+C before ordinary input can end a selection or a pending paste.
	if key, ok := msg.(tea.KeyPressMsg); ok && key.String() == "ctrl+c" {
		return m.pressCtrlC(key, time.Now())
	}
	if event, ok := msg.(ctrlCExpired); ok {
		if !m.ctrlQuit.waiting && m.ctrlQuit.deadline == event.deadline {
			m.ctrlQuit = ctrlCState{}
		}
		return nil
	}
	if m.ctrlQuit.waiting {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseMsg, tea.PasteMsg:
			if m.isInstallCancelOnExit(msg) {
				m.cancelTask(false)
				m.layout()
			}
			return nil
		}
	} else if m.ctrlQuit.hint != "" {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.MouseClickMsg, tea.PasteMsg, tea.BlurMsg:
			intercepted := m.ctrlCNoticeIntercepts(msg)
			m.ctrlQuit = ctrlCState{}
			if intercepted {
				return nil
			}
		}
	}
	switch msg.(type) {
	case tea.BlurMsg, tea.KeyPressMsg, tea.PasteMsg, tea.MouseClickMsg:
		m.profileDialogs.yamlPaste.abandon()
	}
	switch msg.(type) {
	case tea.BlurMsg, tea.WindowSizeMsg, tea.MouseWheelMsg, tea.KeyPressMsg, tea.PasteMsg:
		m.endTextareaDrag()
	}
	if mouse, ok := msg.(tea.MouseMsg); ok && m.page == "overview" && (m.form == "" || m.form == "website-list") {
		wasDragging := m.overview.Dragging()
		handled, cmd := m.overviewWebsiteDragMouse(mouse)
		if handled {
			m.layout()
			return cmd
		}
		if wasDragging && !m.overview.Dragging() {
			// A lost release may be followed by a hover on empty space.
			// Repaint the cleared gesture even when hover itself stays empty.
			m.layout()
		}
	}
	if motion, ok := msg.(tea.MouseMotionMsg); ok {
		if handled, cmd := m.updateDashboardHover(motion); handled {
			return cmd
		}
	}
	if mouse, ok := msg.(tea.MouseMsg); ok && m.updateRulesMouse(mouse) {
		return nil
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && m.updateProxyWheel(wheel) {
		return nil
	}
	var cmd tea.Cmd
	previousPage, initialFocus := m.page, m.tooltipFocus()
	wasProbeVisible := m.probeSpinnerVisible()
	switch v := msg.(type) {
	case tooltipDelayMsg:
		if !m.tooltip.showAfterDelay(v) {
			return nil
		}
		m.renderLayout()
		return m.syncNotificationTimers(time.Now())
	case *tooltipFocusMsg:
		if !m.tooltip.showFocused(v, m.tooltipFocus()) {
			return nil
		}
		m.renderLayout()
		return m.syncNotificationTimers(time.Now())
	case tea.FocusMsg:
		// Another client may have changed the desktop while this terminal
		// was in the background. Reuse the next verified status read.
		if m.blurred && m.snapshotReady && m.snapshot.Capabilities.SystemProxy.Supported &&
			(m.page == "overview" || m.page == "settings") {
			m.runtime.refreshNeeded = true
		}
		m.blurred = false
	case tea.BlurMsg:
		m.blurred = true
		m.switchMotion = switchMotion{}
		m.overview.CancelDrag()
		m.cancelProfileDrag()
		if strings.HasPrefix(m.hover, overview.WebsiteDragPrefix) {
			m.hover = ""
		}
	case websiteListSavedMsg:
		cmd = m.acceptWebsiteList(v)
	case websiteChangeMsg:
		cmd = m.acceptWebsiteChange(v)
	case mirrorOpenFailedMsg:
		if !m.quitting && m.targetVisible(v.target) {
			m.showMirrorGuideURL()
		}
	case customizationResult:
		if v.review != nil {
			cmd = m.reviewOverride(v.id, v.review)
			break
		}
		cmd = m.acceptCustomization(v)
	case workspaceLocalDiff:
		m.acceptWorkspaceLocalDiff(v)
	case lingerAuthorizationMsg:
		cmd = m.finishLingerAuthorization(v)
	case profileEditorOpenedMsg:
		cmd = m.acceptProfileEditor(v)
	case overrideEditorPreparedMsg:
		cmd = m.acceptOverrideExternal(v)
	case runtimeConfigLoadedMsg:
		cmd = m.acceptRuntimeConfig(v)
	case profileEditorExitedMsg:
		cmd = m.finishProfileEditor(v)
	case profileSettingsLoadedMsg:
		cmd = m.acceptProfileSettings(v)
	case proxies.DelayWake:
		frame := m.proxyFrame()
		cmd = frame.AcceptDelay(v)
		cmd = tea.Batch(m.applyProxyFrame(frame), cmd)
	case proxies.TestCanceledExpired:
		m.proxies.ExpireCanceledTest(v)
	case keyHintsProgressMsg:
		if !m.keyHints.pending || m.keyHints.generation != v.generation {
			return nil
		}
		m.keyHints.showPending = true
	case keyHintsSavedMsg:
		cmd = m.acceptKeyHintsSaved(v)
	case preferenceSaved:
		if !m.finishJob(v.preferenceJobID()) {
			return nil
		}
		cmd = v.applyPreference(m)
		if m.quitting && !m.keyHints.pending {
			return tea.Quit
		}
	case clientInstalled:
		m.finishClientInstall(v)
		if m.quitting && !m.busy && !m.keyHints.pending {
			return tea.Quit
		}
	case clientUpdateResult:
		m.acceptClientUpdate(v)
	case notice.Expired:
		m.expireNotification(v)
	case network.RandomPortResult:
		m.networkEditor().AcceptRandomPort(v)
	case network.BindAddressesResult:
		m.networkEditor().AcceptBindAddresses(v)
	case settingsLoadProgressMsg:
		if uint64(v) != m.id || !m.busy || m.opCtx.Err() != nil {
			return nil
		}
		switch {
		case m.job == "ports-load" && m.network.Open && !m.network.Cancelling:
			m.network.Step, m.network.Problem = "loading", ""
			m.message = m.networkLoadingMessage()
		case m.job == "profile.settings.load" && m.form == "profile-settings":
			m.profileDialogs.fields.opening = false
			m.message = m.tr("profile_settings.loading")
		default:
			return nil
		}
		cmd = m.spinner.Tick
	case networkMsg:
		if v.id != m.id || !m.network.Open {
			return nil
		}
		cmd = m.acceptNetwork(v)
		if m.quitting && !m.busy && !m.keyHints.pending {
			return tea.Quit
		}
	case controlCopyMsg:
		cmd = m.acceptControlCopy(v)
	case proxyCopyMsg:
		cmd = m.acceptProxyCopy(v)
	case coreStatusMsg:
		m.acceptCoreStatus(v)
	case profileCheckDone:
		m.finishProfileCheck(v)
	case tea.ColorProfileMsg:
		m.colorProfile = v.Profile
		m.arrival.colored = true
	case terminal.TextSizingMsg, tea.ImageSupportMsg, tea.ModeReportMsg, tea.EnvMsg, uv.UnknownOscEvent, uv.UnknownApcEvent, uv.PrimaryDeviceAttributesEvent:
		return m.updateTerminalCapabilities(v)
	case tea.BackgroundColorMsg:
		if v.Color != nil && m.theme == prefs.ThemeAuto {
			m.terminalLight = !v.IsDark()
		}
	case providers.ReadResult, providers.Poll, providers.UpdateResult:
		cmd = m.updateProviders(v)
	case rules.ReadResult:
		if m.acceptRules(v) && v.Err == nil {
			cmd = m.observeCoreState(v.Snapshot.State)
		}
	case runtimeResultMsg:
		metrics := m.proxyMetricsOnly(v)
		cmd = m.acceptRuntime(v)
		if metrics && m.sidebarRatesUnchanged() {
			return tea.Batch(cmd, m.syncNotificationTimers(time.Now()))
		}
	case overview.IPResult:
		m.overview.AcceptIP(v)
	case overview.WebsiteTestResult:
		cmd = m.overview.AcceptWebsiteTest(m.ctx, m.backend.TestWebsite, v)
	case logs.RecoveryExpired:
		m.logs.ExpireRecovery(v)
	case runtimeEndedMsg:
		cmd = m.acceptRuntimeEnded(v)
	case runtimeRetryMsg:
		if v.generation == m.runtime.generation && !m.runtime.active {
			cmd = m.syncRuntime()
		}
	case parentCanceledMsg:
		m.overview.Stop()
		m.proxies.CloseTests()
		m.stopRuntime()
		m.rules.Stop()
		m.providers.Stop()
		m.stopCoreStatus()
		if m.busy {
			m.cancelTask(true)
		} else {
			return tea.Quit
		}
	case tea.WindowSizeMsg:
		cmd = tea.Batch(cmd, m.resize(v))
	case geoInventoryMsg:
		if m.geo != v.owner {
			return nil
		}
		m.geo.accept(v)
	case resultMsg:
		if v.overrideReview != nil {
			cmd = m.reviewOverride(v.id, v.overrideReview)
			break
		}
		customDocumentSaved := m.form == "profile-document" && m.profileDialogs.customization.returnFromDoc && v.actionSucceeded && v.id == m.id
		var done bool
		cmd, done = m.acceptActionResult(v)
		if done {
			return cmd
		}
		if m.geo != nil && m.notification.operation.Key == settings.GeoID {
			m.geo.result, m.geo.failed = m.message, m.failure != ""
			if m.geo.failed {
				m.geo.result = m.failure
			}
			cmd = tea.Batch(cmd, m.readGeoInventory())
		}
		if customDocumentSaved {
			cmd = tea.Batch(cmd, m.refreshCustomizationDocument(v.err))
		}
	case wizardMsg:
		if !m.finishJob(v.id) {
			return nil
		}
		cmd = m.acceptWizardResult(v)
		if m.quitting && !m.keyHints.pending {
			return tea.Quit
		}
	case inlineVersionMsg:
		m.acceptInlineVersion(v)
	case downloads.Result:
		if v.ID != m.id {
			return nil
		}
		cmd = m.handleDownloadResult(v)
		if m.quitting && !m.busy && !m.keyHints.pending {
			return tea.Quit
		}
	case nextProgressMsg:
		if m.job == "client-install" && v.id == m.id && v.ctx.Err() == nil {
			m.clientUpdate.detail = m.tr("client_update.progress", float64(v.progress.Downloaded)/(1<<20))
			if v.progress.Stage == "verify" {
				m.clientUpdate.detail = m.tr("client_update.verify")
			}
			cmd = waitProgress(v.ctx, v.updates)
		} else {
			cmd = m.advanceInstallProgress(v)
		}
	case spinner.TickMsg:
		if v.ID == m.probeSpinner.ID() {
			if m.probeSpinnerVisible() {
				m.probeSpinner, cmd = m.probeSpinner.Update(v)
				if cmd != nil {
					m.renderLayout()
				}
			}
			return cmd
		}
		if next, handled := m.providers.Tick(v); handled {
			if next != nil {
				m.renderLayout()
			}
			return next
		}
		if !m.busy {
			return nil
		}
		previousFrame := m.spinner.View()
		m.spinner, cmd = m.spinner.Update(v)
		if cmd == nil {
			return nil
		}
		if m.advanceSelectionNotice(previousFrame) {
			return tea.Batch(cmd, m.syncNotificationTimers(time.Now()))
		}
	case profiles.PathMatchesMsg:
		if m.pathForm() {
			m.paths.Accept(v)
		}
	case tea.ClipboardMsg:
		if v.Clipboard() == ansi.SystemClipboard {
			cmd = m.acceptTerminalClipboard(v.Content)
		}
	case yamlPasteTimeout:
		m.expireYAMLClipboard(v)
	case profiles.PasteTimeout:
		if v.Deadline == m.profilesUI.PasteDeadline {
			cmd = m.finishProfilePaste("")
		}
	case tea.MouseMsg:
		previousScroll := m.scroll
		cmd = m.inputMouse(v)
		if _, wheel := v.(tea.MouseWheelMsg); wheel && m.page == "rules" && m.scroll != previousScroll {
			g := m.viewport()
			m.scroll = min(m.scroll, max(0, m.total-g.Height))
			point := v.Mouse()
			m.hover = m.rulesPointerTarget(point.X, point.Y)
		}
	case tea.PasteMsg:
		cmd = m.forwardTextInput(v)
	case tea.KeyPressMsg:
		if e := m.activeYAMLClipboardEditor(); e != nil && yamlPasteKey(e, v) {
			cmd = m.requestYAMLClipboard(e)
			break
		}
		var quit bool
		cmd, quit = m.handleKey(v)
		if quit {
			return cmd
		}
		if m.quittingSelection() {
			// A queued switch tick can beat the cancellation result and
			// send a whole disabled grid over SSH. Give cleanup a fresh
			// spinner ID and one normal frame interval. The result can
			// still quit immediately, without waiting for this tick.
			m.spinner = spinner.New(spinner.WithSpinner(spinner.MiniDot))
			var tick tea.Cmd
			m.spinner, tick = m.spinner.Update(m.spinner.Tick())
			return tea.Batch(cmd, tick)
		}
	default:
		cmd = m.forwardTextInput(msg)
	}
	if m.about != nil {
		switch msg.(type) {
		case tea.WindowSizeMsg, tea.BlurMsg, tea.FocusMsg, tea.ColorProfileMsg:
			_, animation := m.about.Handle(msg)
			cmd = tea.Batch(cmd, animation)
		}
	}
	if m.ctrlQuit.waiting && !m.busy && !m.keyHints.pending {
		exit := m.ctrlCWorkSettled()
		if m.quitting {
			return exit
		}
		cmd = tea.Batch(cmd, exit)
	}
	m.reconcileStartPort()
	m.discardStaleProxyCopy()
	m.syncNotification()
	inline := m.syncInlineInstall()
	m.reconcileProfiles()
	previousFocus := m.focus
	nextProxies := m.syncProxies()
	if result, ok := msg.(resultMsg); ok && result.actionSucceeded && result.hasSnapshot && m.page == "proxies" &&
		previousFocus == m.notification.operation.Key && previousFocus == "mode."+m.snapshot.Mode.Actual {
		// An explicitly activated mode keeps Enter while its list restores its scroll.
		m.focus = previousFocus
	}
	m.reconcileMenu()
	var completion tea.Cmd
	if m.pathForm() {
		completion = m.paths.Request(m.pathInputValue())
	} else {
		m.paths.Reset()
	}
	next := m.syncRuntime()
	if lookup := m.syncIPInfo(false); lookup != nil {
		cmd = tea.Batch(cmd, lookup)
	}
	nextRules := m.syncRules()
	nextProviders := m.syncProviders()
	if expiry := m.syncProfileExpiry(msg, previousPage); expiry != nil {
		cmd = tea.Batch(cmd, expiry)
	}
	if m.page != previousPage {
		m.cancelClientUpdate()
		m.tooltip.dismiss()
	}
	if m.overview.Dragging() && (!m.websiteInteractionsAvailable() || m.menu.IsOpen()) {
		m.overview.CancelDrag()
	}
	if m.profilesUI.Drag.Active() && !m.profileDragAvailable() {
		m.cancelProfileDrag()
	}
	var focusRequest string
	if key, ok := msg.(tea.KeyPressMsg); ok && m.tooltipFocus() != initialFocus {
		switch key.String() {
		case "tab", "shift+tab", "left", "right", "up", "down", "h", "j", "k", "l", "home", "end", "pgup", "pgdown":
			m.tooltip.leaveIcon()
			focusRequest = m.tooltipFocus()
		}
	}
	if !wasProbeVisible && m.probeSpinnerVisible() {
		// A fresh spinner ignores ticks left over from an earlier run.
		m.probeSpinner = spinner.New(spinner.WithSpinner(spinner.MiniDot))
		cmd = tea.Batch(cmd, m.probeSpinner.Tick)
	}
	if tick := m.providers.TakeFirstTick(); tick != nil {
		cmd = tea.Batch(cmd, tick)
	}
	cmd = tea.Batch(cmd, m.loadWorkspaceLocalDiff())
	m.prepareArrival()
	pending := m.wheelFrame != nil
	var held bool
	if wheel, ok := msg.(tea.MouseWheelMsg); ok && m.page == "overview" {
		var paint tea.Cmd
		paint, held = m.holdOverviewWheel(wheel)
		cmd = tea.Batch(cmd, paint)
	}
	if !held && !m.deferProxyLayout() {
		m.layout()
		if _, wheel := msg.(tea.MouseWheelMsg); m.routeMembers == nil && m.proxyScroll != nil && (wheel || pending || m.proxyScroll.last == 0) {
			// Notices, a service change, or a resize can interrupt a batch.
			m.rememberProxyScroll()
		}
	}
	if focusRequest != "" && focusRequest == m.tooltipFocus() {
		cmd = tea.Batch(cmd, m.tooltip.delayFocus(focusRequest))
	}
	if animation := m.syncSwitchMotion(); animation != nil {
		cmd = tea.Batch(cmd, animation)
	}
	timers := m.syncNotificationTimers(time.Now())
	if inline != nil || timers != nil || completion != nil || next != nil || nextRules != nil || nextProviders != nil || nextProxies != nil {
		return tea.Batch(cmd, inline, timers, completion, next, nextRules, nextProviders, nextProxies)
	}
	return cmd
}
