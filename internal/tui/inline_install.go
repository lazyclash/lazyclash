package tui

import (
	"errors"
	"path/filepath"
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// First installation uses the shared installation state machine, while the
// overview owns its layout, scrolling and navigation. Installed-core management
// keeps the modal because replacement and upgrades need an impact review.
func (m *Model) inlineInstallVisible() bool {
	rechecking := m.wizard.failedKind == "prepare" || m.wizard.step == stepConfirm && m.wizard.plan.ExistingVersion != ""
	return m.completedInstall != nil || m.wizard.inline && m.snapshotReady &&
		(m.wizard.step == stepInstalling || m.wizard.step == stepResult || !m.snapshotStale && (!m.snapshot.Installed || rechecking))
}

func (m *Model) inlineInstallFocused() bool {
	return m.page == "overview" && !m.sidebarOpen && m.inlineInstallVisible() &&
		(strings.HasPrefix(m.focus, "setup.") || m.focus == "content" && m.inlineInstallState().step == stepInstalling)
}

// The overview owns the result until acknowledgement. Settings can use the
// shared wizard for unrelated network and core-management dialogs meanwhile.
func (m *Model) inlineInstallState() wizardState {
	if m.completedInstall != nil {
		return *m.completedInstall
	}
	return m.wizard
}

func (m *Model) syncInlineInstall() tea.Cmd {
	m.reconcileInstallResult()
	if m.inlineVersionCtx != nil && (!m.wizard.inline || m.snapshot.Installed || m.snapshotStale || m.installPlatformUnavailable() || m.snapshot.ReleaseDownloadDiagnostic != nil) {
		m.stopInlineVersionCheck()
	}
	if m.completedInstall != nil || m.wizard.inline || m.busy || m.quitting || m.page != "overview" || m.feedbackDialogOpen() || !overviewSetupVisible(m.navigationOptions()) {
		return nil
	}
	return m.beginInlineInstall(false, false)
}

func (m *Model) installPlatformUnavailable() bool {
	return corestatus.InstallIssue(m.snapshot, m.locale) != ""
}

func (m *Model) beginInlineInstall(local, takeFocus bool) tea.Cmd {
	if m.job == "install" || m.quitting {
		return nil
	}
	if m.busy {
		if !m.wizard.inline || (m.job != "check-update" && m.job != "resolve" && m.job != "prepare") {
			return nil
		}
		m.abortLookup()
	}
	if !m.wizard.inline || m.wizard.step == stepResult {
		cfg := m.wizard.cfg
		m.wizard = newWizard()
		m.wizard.cfg = cfg
		m.wizard.resetDownloadDraft()
		m.wizard.prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
		m.wizard.inline = true
	}
	m.wizard.open, m.wizard.networkOpen = false, false
	m.wizard.step = stepVersion
	m.wizard.focus, m.wizard.installRequested = "install", false
	if takeFocus {
		m.browsePage("overview")
		m.focus, m.scroll = "setup.install", 0
	} else if m.page == "overview" && m.focus == "core.install" {
		m.focus = "setup.install"
	}
	if m.installPlatformUnavailable() {
		m.blurInlineInput()
		if strings.HasPrefix(m.focus, "setup.") {
			m.focus, m.scroll = "content", 0
		}
		return nil
	}
	if local || m.snapshot.ReleaseDownloadDiagnostic != nil {
		if !m.wizard.localMode {
			m.wizardActivate("local-mode")
			m.message, m.failure = "", ""
		}
		if local || takeFocus || m.focus == "setup.install" {
			m.focus, m.wizard.focus = "setup.local", "local"
			m.wizard.local.Focus()
			m.revealContentFocus()
			return textinput.Blink
		}
		return nil
	}
	m.wizard.localMode = false
	if m.wizard.updateCheck.LatestVersion != "" || m.wizard.specific {
		return nil
	}
	return m.checkInstallVersion()
}

func (m *Model) openWizard(local bool) tea.Cmd {
	if !m.snapshotReady || m.snapshotStale && !m.snapshot.Installed {
		return nil
	}
	if m.snapshotReady && !m.snapshot.Installed {
		return m.beginInlineInstall(local, true)
	}
	if m.busy || m.quitting {
		return nil
	}
	m.wizard.inline = false
	return m.openManagementWizard(local)
}

func (m *Model) handleInlineWizardResult(v wizardMsg) tea.Cmd {
	previous := m.focus
	focused := m.inlineInstallFocused()
	// A failed follow-up read cannot undo the completed installation.
	// Update still receives the original error for its status notification.
	if m.wizard.inline && v.installCommitted && v.refreshError != nil {
		v.err = nil
	}
	cmd := m.handleWizardResult(v)
	if !m.wizard.inline || v.kind == "save-network" {
		return cmd
	}
	var transport *download.Error
	if v.kind == "install" && m.wizard.failedStage == "download" && v.refreshError == nil &&
		errors.As(v.err, &transport) && !diagnostic.RequiresAttention(v.err) && !m.wizard.cancelling {
		m.wizard.err = m.tr("dashboard.setup.packageInterrupted")
	}
	if v.kind == "install" && m.wizard.cancelling && diagnostic.CancellationOnly(v.err) && !m.snapshot.Installed {
		m.wizard.step, m.wizard.focus = stepVersion, "install"
		m.wizard.err, m.wizard.failedKind, m.wizard.failedStage = "", "", ""
		m.wizard.cancelling, m.wizard.installCancelled = false, true
		m.wizard.transfers = installTransfers{}
		m.message = m.tr("dashboard.setup.installCancelled")
	}
	// Results may arrive after a page switch or a Tab. Only replace the control
	// that owned this operation; a background result never moves page focus.
	if focused && !m.wizard.networkOpen {
		switch v.kind {
		case "install-check":
			switch previous {
			case "setup.install", "setup.resolve", "setup.change-route", "setup.choose-file":
				m.focus = "setup.install"
				if v.err != nil {
					m.focus = "setup.resolve"
				}
			}
		case "install", "upgrade":
			m.focus = m.installResultFocus()
			if m.wizard.installCancelled {
				m.focus = "setup.install"
			} else if m.wizard.err != "" {
				m.focus = "setup.retry"
			}
		case "prepare":
			if m.wizard.step == stepConfirm && m.wizard.focus == "back" {
				m.focus = "setup.back"
			}
		}
		if m.wizard.err != "" && (previous == "setup.install" || previous == "setup.resolve") && (v.kind == "resolve" || v.kind == "prepare") {
			m.focus = "setup.resolve"
			if v.kind == "prepare" && m.wizard.localMode {
				m.focus = "setup.local"
				m.wizard.local.Focus()
			}
		}
		if m.focus != previous {
			m.revealContentFocus()
		}
	}
	if m.wizard.err != "" {
		m.failure = m.wizard.err
	} else {
		m.failure = ""
	}
	if v.kind == "install" && v.err == nil {
		w := &m.wizard
		m.completedInstall = &wizardState{step: stepResult, result: v.result, localMode: w.localMode,
			transfers: w.transfers, progress: w.progress, plan: w.plan}
		m.wizard.inline = false
	}
	return cmd
}

func (m *Model) inlineInputActive() bool {
	return m.page == "overview" && m.inlineInstallVisible() && !m.sidebarOpen &&
		!m.wizard.open && !m.wizard.networkOpen &&
		!m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) &&
		m.inlineField(m.focus) != nil
}

func (m *Model) inlineField(id string) *textinput.Model {
	w := &m.wizard
	if w.step != stepVersion {
		return nil
	}
	switch id {
	case "setup.local":
		if w.localMode {
			return &w.local
		}
	case "setup.version-input":
		if !w.localMode && w.specific {
			return &w.version
		}
	case "setup.prefix", "setup.proxy-url":
		if !w.localMode {
			return w.downloadField(strings.TrimPrefix(id, "setup."))
		}
	}
	return nil
}

const minInstallColumns = 38

func (m *Model) inlineInstallCompact(width int) bool {
	return width < 34 || m.width < minInstallColumns || dashboardGeometry(m.dashboardOptions()).height < 6
}

func (m *Model) updateInlineInput(msg tea.Msg) tea.Cmd {
	if !m.inlineInputActive() {
		return nil
	}
	if !m.inputVisible(m.focus) {
		// A wheel event can move the focused field offscreen. Discard
		// hidden edits and only scroll back on an explicit user gesture.
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, nil:
			m.revealContentFocus()
		}
		return nil
	}
	m.wizard.focus = strings.TrimPrefix(m.focus, "setup.")
	return m.updateWizardInput(msg)
}

func (m *Model) blurInlineInput() {
	m.wizard.local.Blur()
	m.wizard.version.Blur()
	m.wizard.prefix.Blur()
	m.wizard.proxy.Blur()
}

func (m *Model) inlineCanInstall() bool {
	if m.busy || m.quitting || m.installPlatformUnavailable() || (m.wizard.err != "" && m.wizard.failedKind != "save-network") || m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) {
		return false
	}
	w := m.wizard
	if w.step == stepConfirm {
		return w.plan.BlockedReason == ""
	}
	if w.step != stepVersion {
		return false
	}
	if w.localMode {
		return filepath.IsAbs(strings.TrimSpace(w.local.Value()))
	}
	if m.snapshot.ReleaseDownloadDiagnostic != nil || m.inlineDownloadRoute().ValidateForSave() != nil {
		return false
	}
	if w.specific {
		return strings.TrimSpace(w.version.Value()) != ""
	}
	return w.updateCheck.LatestVersion != "" || m.inlineRouteChanged()
}

func (m *Model) inlineInstallHint() string {
	if m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) && m.job != "install" {
		return m.tr("navigation.hints.back")
	}
	if m.inlineInputActive() {
		if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
			return m.controlActionHelp(m.tr("dashboard.setup.finishAddress"))
		}
		if m.wizard.err != "" && (m.wizard.failedKind == "resolve" || m.wizard.failedKind == "prepare") {
			return m.controlActionHelp(m.tr("empty.retry"))
		}
		if !m.inlineCanInstall() {
			return m.tr("navigation.hints.browse")
		}
		return m.tr("dashboard.setup.inputHint")
	}
	if m.focus == "setup.install" && !m.inlineCanInstall() {
		return m.tr("navigation.hints.browse")
	}
	w := m.inlineInstallState()
	if w.readingInstallStatus() {
		return m.tr("navigation.content")
	}
	if w.step == stepInstalling {
		if m.focus == "content" {
			return m.tr("dashboard.setup.progressBrowseHint", m.installCancelLabel(w))
		}
		return m.tr("dashboard.setup.progressHint", m.installCancelLabel(w))
	}
	if w.step == stepResult {
		switch m.focus {
		case "setup.import":
			if !m.busy && m.canImportAfterInstall() {
				return m.controlActionHelp(m.tr("dashboard.setup.importSubscription"))
			}
		case "setup.geo-details":
			if w.details {
				return m.controlActionHelp(m.tr("wizard.details_hide"))
			}
			return m.controlActionHelp(m.tr("wizard.details_show"))
		}
		return m.tr("dashboard.setup.resultHint")
	}
	return m.tr("dashboard.setup.hint")
}

func (m *Model) inlineInstallKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if !m.inlineInstallFocused() {
		return false, nil
	}
	key := k.String()
	if key == "esc" && m.wizard.readingInstallStatus() {
		m.returnToNavigation()
		return true, nil
	}
	if m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) {
		if key == "esc" {
			if m.job == "install" {
				m.cancelTask(false)
			} else {
				m.returnToNavigation()
			}
			return true, nil
		}
		switch key {
		case "q", "tab", "shift+tab", "1", "2", "3", "4", "5", "6", "7":
			return false, nil
		default:
			return !bubbleskey.Matches(k, toggleKeyHintsKey), nil
		}
	}
	editing := m.completedInstall == nil && m.inlineInputActive()
	if !editing {
		if shortcuts.InstallLanguage.Matches(k) && m.installLanguageAvailable() {
			if k.IsRepeat {
				return true, nil
			}
			return true, m.switchInstallLanguage()
		}
		if m.sceneKey(k) {
			return true, nil
		}
	}
	if key == "enter" || !editing && (key == "space" || key == " ") {
		if m.revealBeforeActivation(k) || !m.targetVisible(m.focus) {
			return true, nil
		}
		if editing {
			if !m.inputVisible(m.focus) {
				m.revealContentFocus()
				return true, nil
			}
			if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
				if m.busy {
					return true, nil
				}
				if err := m.inlineDownloadRoute().ValidateForSave(); err != nil {
					m.downloadFieldError(err)
					m.wizard.failedKind = "save-network"
					return true, nil
				}
				m.blurInlineInput()
				m.focus, m.wizard.focus = "setup.install", "install"
				m.revealContentFocus()
				return true, nil
			}
			if m.wizard.err != "" && (m.wizard.failedKind == "prepare" || m.wizard.failedKind == "resolve") {
				return true, m.inlineInstallActivate("setup.resolve")
			}
			return true, m.inlineInstallActivate("setup.install")
		}
		return true, m.inlineInstallActivate(m.focus)
	}
	if m.completedInstall != nil {
		return false, nil
	}
	if editing {
		switch key {
		case "tab", "shift+tab":
			delta := 1
			if key == "shift+tab" {
				delta = -1
			}
			m.blurInlineInput()
			m.cycleFocus(delta)
			return true, textinput.Blink
		case "esc":
			m.blurInlineInput()
			m.returnToNavigation()
			return true, nil
		default:
			return true, m.updateInlineInput(k)
		}
	}
	// A read-only first-run query must not trap users who want to import a
	// profile, choose another route, or use an executable they already have.
	if key == "n" && m.job != "install" {
		m.openNetwork()
		return true, nil
	}
	if m.job != "install" && (key == "a" || key == "b" || key == "i") {
		if m.busy {
			m.abortLookup()
		}
		m.wizard.installRequested = false
		return false, nil
	}
	switch key {
	case "esc":
		if m.job == "install" {
			m.cancelTask(false)
			return true, nil
		}
	}
	return false, nil
}

func (m *Model) inlineInstallActivate(id string) tea.Cmd {
	if handled, cmd := m.clearInputField(id); handled {
		return cmd
	}
	if !strings.HasPrefix(id, "setup.") || m.page != "overview" || !m.inlineInstallVisible() || m.quitting {
		return nil
	}
	w := &m.wizard
	action := strings.TrimPrefix(id, "setup.")
	if m.completedInstall != nil {
		switch action {
		case "geo-details":
			m.completedInstall.details = !m.completedInstall.details
			m.revealContentFocus()
		case "done":
			if !m.startingInstalledCore() {
				m.dismissInstallResult()
			}
		case "import":
			if !m.busy && m.canImportAfterInstall() {
				m.dismissInstallResult()
				m.navigate("profiles")
				m.scene.firstImport = !m.snapshot.HasRun && !profileview.HasSaved(m.snapshot.Profiles)
				m.focusBodyControl("profiles.url")
				_, cmd := m.profileAction("profiles.url")
				return cmd
			}
		case "start":
			if !m.busy && m.installResultAction() == "start" {
				cmd := m.setCoreRunning(true)
				m.completedInstall.startRequest = m.id
				m.completedInstall.startError = ""
				m.notification.operation.Inline = true
				return cmd
			}
		case "refresh":
			if !m.busy && m.installResultAction() == "refresh" {
				return m.refresh()
			}
		}
		return nil
	}
	w.focus = action
	if m.installPlatformUnavailable() && w.step != stepInstalling {
		return nil
	}
	if m.job == "install" {
		if action == "details" && !w.readingInstallStatus() {
			m.toggleTransferDetails()
		} else if action == "cancel" {
			return m.wizardActivate(action)
		}
		return nil
	}
	if m.busy {
		switch action {
		case "network", "version", "method":
		case "local", "version-input", "prefix", "proxy-url":
			if m.job != "resolve" && m.job != "prepare" && m.job != "check-update" {
				return nil
			}
			m.abortLookup()
		default:
			return nil
		}
	}
	switch action {
	case "version", "method":
		if w.step == stepVersion {
			m.openPageSelectionMenu("overview", id, m.installSelect(id))
		}
	case "back":
		if w.step != stepConfirm {
			return nil
		}
		return m.beginInlineInstall(w.localMode, true)
	case "done":
		if w.step != stepResult {
			return nil
		}
		if w.err != "" {
			w.transfers = installTransfers{}
			m.returnToInstallForm()
			break
		}
		w.inline = false
		m.failure, m.message = "", ""
		m.scroll = 0
		m.blurInlineInput()
		m.returnToNavigation()
	case "job-route":
		if w.step == stepResult && w.err != "" && !w.localMode {
			m.openNetwork()
		}
	case "network":
		m.openNetwork()
	case "change-route":
		if w.failedKind == "install-check" {
			w.focus, m.focus = "method", "setup.method"
			m.revealContentFocus()
		}
	case "choose-file":
		if w.failedKind == "install-check" {
			return m.beginInlineInstall(true, false)
		}
	case "local", "version-input", "prefix", "proxy-url":
		m.focus = id
		return m.updateInlineInput(nil)
	case "install", "retry", "resolve", "details":
		if action == "install" {
			if !m.inlineCanInstall() {
				return nil
			}
			if w.step == stepVersion && !w.localMode && m.inlineRouteChanged() {
				m.stopInlineVersionCheck()
				w.installRequested = true
				return m.saveInlineRoute()
			}
		}
		cmd := m.wizardActivate(action)
		m.revealContentFocus()
		return cmd
	}
	return nil
}

type inlineInstallDocument struct {
	layout.Block
	model       *Model
	width       int
	clock       inlineInstallClock
	headerGap   layout.Region
	illustrated bool
	roomy       bool
	panel       layout.Region
	lakeRows    int
	statusRow   int
}

type inlineInstallClock struct {
	x, y  int
	label string
}

func (d *inlineInstallDocument) line(value, color string) {
	d.Lines = append(d.Lines, strings.Split(layout.Wrap(theme.Render(value, color, theme.Panel, false), d.width), "\n")...)
}

func (d *inlineInstallDocument) space() { d.Lines = append(d.Lines, "") }

func (d *inlineInstallDocument) control(action, label string) {
	id := "setup." + action
	kind := components.ButtonSecondary
	if action == "details" {
		kind = components.ButtonText
	}
	value := components.ButtonWithin(d.width, label, components.ButtonOptions{Kind: kind, Surface: theme.Panel,
		Focused: d.model.pagePointer.Keyboard(d.model.focus) == id, Hovered: d.model.hover == id, Plain: d.model.buttonPlain()})
	row := len(d.Lines)
	d.Lines = append(d.Lines, layout.Crop(value, d.width))
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: row, W: min(d.width, ansi.StringWidth(value)), H: 1})
}

func (d *inlineInstallDocument) buttons(buttons ...wizardButton) {
	d.Append(d.buttonGroup(buttons, false))
}

func (d *inlineInstallDocument) buttonGroup(buttons []wizardButton, footer bool) layout.Block {
	room := d.width
	row := make([]components.ButtonSpec, len(buttons))
	for i, button := range buttons {
		id := "setup." + button.ID
		primary := false
		if i == len(buttons)-1 {
			switch button.ID {
			case "install", "retry", "start", "refresh", "import":
				primary = true
			case "resolve":
				// Error recovery uses this group; the ordinary Check again uses control.
				primary = d.model.wizard.err != ""
			}
		}
		kind := components.ButtonSecondary
		if primary {
			kind = components.ButtonPrimary
		} else if footer {
			kind = components.ButtonText
		}
		blocked := button.ID == "install" && !d.model.inlineCanInstall() || d.model.wizard.cancelling && button.ID == "cancel" ||
			(button.ID == "start" || button.ID == "refresh" || button.ID == "import") && d.model.busy || button.ID == "done" && d.model.startingInstalledCore()
		compact := button.ID == "change-route" || button.ID == "choose-file" || button.ID == "resolve"
		options := components.ButtonOptions{
			Kind: kind, Surface: theme.Panel, Compact: compact, Focused: !blocked && d.model.pagePointer.Keyboard(d.model.focus) == id, Hovered: d.model.hover == id,
			Disabled: blocked && !d.model.busy, Busy: blocked && d.model.busy, Plain: d.model.buttonPlain(),
		}
		if button.ID == "install" && d.model.wizard.step == stepVersion {
			options.Compact = true
			options.Width = max(d.model.installLabelWidth("wizard.download_install"), d.model.installLabelWidth("dashboard.setup.installLocal"))
			source, route := (installSourceForm{model: d.model}).minFieldWidths()
			room -= source + route + 2 // Keep both fields and their gaps on the same line.
		}
		row[i] = components.ButtonSpec{ID: id, Label: button.Label, Options: options}
	}
	var group layout.Block
	line := ""
	for _, button := range components.FitButtons(room, row...) {
		label := layout.Crop(components.Button(button.Label, button.Options), d.width)
		width := ansi.StringWidth(label)
		if line != "" && ansi.StringWidth(line)+width > d.width {
			group.Lines = append(group.Lines, line)
			line = ""
		}
		if footer && (button.Options.Kind == components.ButtonPrimary || button.ID == "setup.details") {
			line += strings.Repeat(" ", d.width-ansi.StringWidth(line)-width)
		}
		if !button.Options.Disabled && !button.Options.Busy {
			group.Targets = append(group.Targets, layout.Region{ID: button.ID, X: ansi.StringWidth(line), Y: len(group.Lines), W: width, H: 1})
		}
		line += label
	}
	if line != "" {
		group.Lines = append(group.Lines, line)
	}
	return group
}

func (d *inlineInstallDocument) floating() bool { return d.panel.X > 0 }

func (m *Model) inlineInstallBody(width int) (string, []layout.Region) {
	card := m.inlineInstallCard(m.navigationOptions(), width)
	if card.floating() {
		// Preserve logical text positions without rasterizing the scene.
		p := card.panel
		margin := strings.Repeat(" ", p.X)
		for y := p.Y; y < p.Y+p.H; y++ {
			card.Lines[y] = margin + card.Lines[y]
		}
	}
	return strings.Join(card.Lines, "\n"), card.Targets
}

func (m *Model) inlineInstallCard(o dashboardOptions, width int) inlineInstallDocument {
	w := m.inlineInstallState()
	height := dashboardGeometry(o).height
	d := inlineInstallDocument{model: m, illustrated: width >= 46 && m.illustratedInstall(w)}
	// Leave at least eight columns of water on each side. Measure the
	// actual form first: extra inputs and diagnostics can need more rows.
	// A panel that fits can also use the row reserved for a pinned clock.
	available := height + o.BodyTopRows
	if d.illustrated && o.installOnly && width >= 96 && available >= 30 {
		cols := min(96, max(80, width*2/3))
		floating := d
		floating.roomy = available >= 38
		floating.panel.X = (width - cols) / 2
		floating.buildPanel(o, w, cols)
		if available-floating.panel.H >= 15 { // Stacked wordmark and cat, plus water above and below.
			d = floating
		}
	}
	if !d.floating() {
		d.roomy = d.illustrated && o.installOnly && width >= 96 && height >= 38
		d.buildPanel(o, w, width)
	}
	if d.illustrated {
		d.reserveLandscape(width, height)
	}
	return d
}

func (d *inlineInstallDocument) buildPanel(o dashboardOptions, w wizardState, width int) {
	m := d.model
	title := m.tr("dashboard.overview.service")
	inset := 2
	if w.step == stepVersion {
		title = m.tr("dashboard.setup.coreTitle")
	}
	if d.illustrated {
		inset = installPanelInset(width)
	} else if w.step == stepVersion {
		width = min(width, 72)
		if width == 72 {
			inset = 3
		}
	}
	d.width = width
	if m.inlineInstallCompact(width) {
		if reason := corestatus.InstallIssue(m.snapshot, m.locale); w.step == stepVersion && reason != "" {
			d.heading(layout.Crop(title, width), "", theme.Background, w, o.Now)
			d.line(reason, theme.Warning)
			return
		}
		status, _, color := headerCoreState(o)
		if w.coreInstalled() {
			d.installHeader(w, o, title, theme.Background)
			row := m.installTransferRow(w, "Mihomo", o.Now)
			status, color = row.state, row.stateColor
		} else {
			d.heading(layout.Crop(title, width), "", theme.Background, w, o.Now)
		}
		d.Lines = append(d.Lines,
			layout.Crop(theme.Render("Mihomo   ", theme.Foreground, theme.Background, false)+theme.Render(status, color, theme.Background, false), width),
			theme.Render(layout.Crop(m.tr("wizard.enlarge"), width), theme.Foreground, theme.Background, false),
		)
		if w.readingInstallStatus() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(m.tr("dashboard.setup.readingStatus"), width), theme.Muted, theme.Background, false))
		} else if w.step == stepInstalling && !w.coreInstalled() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(m.inlineInstallPhase(w), width), theme.Muted, theme.Background, false))
		}
		return
	}
	d.width = max(1, width-2*inset)
	if d.roomy {
		d.space()
	}
	if d.illustrated {
		if steps := m.installSteps(d.width, w.coreInstalled()); steps != "" {
			d.Lines = append(d.Lines, steps, "")
			if d.roomy {
				d.space()
			}
		}
	}
	d.statusRow = len(d.Lines)
	if w.step != stepVersion {
		d.installHeader(w, o, title, theme.Panel)
		resultGap := w.step == stepResult && (w.err != "" || w.result.GeoData == nil && !d.floating())
		if d.roomy || !d.illustrated || resultGap {
			d.space()
		}
	}
	switch w.step {
	case stepInstalling, stepResult:
		d.installJob(w, o.Now)
	case stepConfirm:
		// An external installation can appear after the initial snapshot. Its
		// replacement still requires the same reviewed plan as core management.
		buttons := []wizardButton{{"back", m.tr("wizard.back")}}
		if w.plan.BlockedReason != "" {
			d.line(layout.Clean(m.locale.Diagnostic(w.plan.BlockedReason, w.plan.BlockedDiagnostic)), theme.Error)
		} else {
			if w.plan.ExistingVersion != "" {
				d.line(m.tr("wizard.replace_summary"), theme.Warning)
				d.line(w.plan.ExistingVersion+" → "+w.plan.Release.Version, theme.Foreground)
			}
			buttons = append(buttons, wizardButton{"install", m.tr("wizard.install")})
		}
		d.buttons(buttons...)
	case stepVersion:
		d.installOptions(o, title)
	}
	if d.roomy {
		d.space()
	}
	d.Lines = layout.Panel(d.Lines, width, len(d.Lines)+2, inset, o.Dim)
	d.panel.W, d.panel.H = width, len(d.Lines)
	d.offsetControls(d.panel.X+inset, 1)
}

func (d *inlineInstallDocument) offsetControls(x, y int) {
	d.statusRow += y
	if d.clock.label != "" {
		d.clock.x += x
		d.clock.y += y
	}
	for i := range d.Targets {
		d.Targets[i].X += x
		d.Targets[i].Y += y
	}
}
