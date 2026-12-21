package tui

import (
	"errors"
	"path/filepath"
	"strings"

	bubbleskey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/frame"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/panels/downloads"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// First installation uses the shared installation state machine, while the
// overview owns its layout, scrolling and navigation. Installed-core management
// keeps the modal because replacement and upgrades need an impact review.
func (m *Model) inlineInstallVisible() bool {
	rechecking := m.wizard.FailedKind == "prepare" || m.wizard.Step == core.Confirm && m.wizard.Plan.ExistingVersion != ""
	return m.completedInstall != nil || m.wizard.Inline && m.snapshotReady &&
		(m.wizard.Step == core.Installing || m.wizard.Step == core.Result || !m.snapshotStale && (!m.snapshot.Installed || rechecking))
}

func (m *Model) inlineInstallFocused() bool {
	return m.page == "overview" && !m.sidebarOpen && m.inlineInstallVisible() &&
		(strings.HasPrefix(m.focus, "setup.") || m.focus == "content" && m.inlineInstallState().Step == core.Installing)
}

// The overview owns the result until acknowledgement. Settings can use the
// shared wizard for unrelated network and core-management dialogs meanwhile.
func (m *Model) inlineInstallState() core.Model {
	if m.completedInstall != nil {
		return *m.completedInstall
	}
	return m.wizard
}

func (m *Model) syncInlineInstall() tea.Cmd {
	m.reconcileInstallResult()
	if m.inlineVersionCtx != nil && (!m.wizard.Inline || m.snapshot.Installed || m.snapshotStale || m.installPlatformUnavailable() || m.snapshot.ReleaseDownloadDiagnostic != nil) {
		m.stopInlineVersionCheck()
	}
	if m.completedInstall != nil || m.wizard.Inline || m.busy || m.quitting || m.page != "overview" || m.feedbackDialogOpen() || !overviewSetupVisible(m.navigationOptions()) {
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
		if !m.wizard.Inline || (m.job != "check-update" && m.job != "resolve" && m.job != "prepare") {
			return nil
		}
		m.abortLookup()
	}
	if !m.wizard.Inline || m.wizard.Step == core.Result {
		cfg := m.downloads.Saved
		m.wizard, m.downloads = core.New(), downloads.New()
		m.downloads.Saved = cfg
		m.downloads.Reset()
		m.downloads.Prefix.Placeholder = m.tr("wizard.network.prefix_placeholder")
		m.wizard.Inline = true
	}
	m.wizard.Open, m.downloads.Open = false, false
	m.wizard.Step = core.Source
	m.wizard.Focus, m.wizard.InstallRequested = "install", false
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
		if !m.wizard.LocalMode {
			m.wizardActivate("local-mode")
			m.message, m.failure = "", ""
		}
		if local || takeFocus || m.focus == "setup.install" {
			m.focus, m.wizard.Focus = "setup.local", "local"
			m.wizard.Local.Focus()
			m.revealContentFocus()
			return textinput.Blink
		}
		return nil
	}
	m.wizard.LocalMode = false
	if m.wizard.UpdateCheck.LatestVersion != "" || m.wizard.Specific {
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
	m.wizard.Inline = false
	return m.openManagementWizard(local)
}

func (m *Model) handleInlineWizardResult(v wizardMsg) tea.Cmd {
	previous := m.focus
	focused := m.inlineInstallFocused()
	// A failed follow-up read cannot undo the completed installation.
	// Update still receives the original error for its status notification.
	if m.wizard.Inline && v.installCommitted && v.refreshError != nil {
		v.err = nil
	}
	cmd := m.handleWizardResult(v)
	if !m.wizard.Inline || v.kind == "save-network" {
		return cmd
	}
	var transport *download.Error
	if v.kind == "install" && m.wizard.FailedStage == "download" && v.refreshError == nil &&
		errors.As(v.err, &transport) && !diag.RequiresAttention(v.err) && !m.wizard.Cancelling {
		m.wizard.Problem = m.tr("dashboard.setup.packageInterrupted")
	}
	if v.kind == "install" && m.wizard.Cancelling && diag.CancellationOnly(v.err) && !m.snapshot.Installed {
		m.wizard.Step, m.wizard.Focus = core.Source, "install"
		m.wizard.Problem, m.wizard.FailedKind, m.wizard.FailedStage = "", "", ""
		m.wizard.Cancelling, m.wizard.InstallCancelled = false, true
		m.wizard.Transfers = core.Transfers{}
		m.message = m.tr("dashboard.setup.installCancelled")
	}
	// Results may arrive after a page switch or a Tab. Only replace the control
	// that owned this operation; a background result never moves page focus.
	if focused && !m.downloads.Open {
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
			if m.wizard.InstallCancelled {
				m.focus = "setup.install"
			} else if m.wizard.Problem != "" {
				m.focus = "setup.retry"
			}
		case "prepare":
			if m.wizard.Step == core.Confirm && m.wizard.Focus == "back" {
				m.focus = "setup.back"
			}
		}
		if m.wizard.Problem != "" && (previous == "setup.install" || previous == "setup.resolve") && (v.kind == "resolve" || v.kind == "prepare") {
			m.focus = "setup.resolve"
			if v.kind == "prepare" && m.wizard.LocalMode {
				m.focus = "setup.local"
				m.wizard.Local.Focus()
			}
		}
		if m.focus != previous {
			m.revealContentFocus()
		}
	}
	if m.wizard.Problem != "" {
		m.failure = m.wizard.Problem
	} else {
		m.failure = ""
	}
	if v.kind == "install" && v.err == nil {
		w := &m.wizard
		m.completedInstall = &core.Model{Step: core.Result, Result: v.result, LocalMode: w.LocalMode,
			Transfers: w.Transfers, Progress: w.Progress, Plan: w.Plan}
		m.wizard.Inline = false
	}
	return cmd
}

func (m *Model) inlineInputActive() bool {
	return m.page == "overview" && m.inlineInstallVisible() && !m.sidebarOpen &&
		!m.wizard.Open && !m.downloads.Open &&
		!m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) &&
		m.inlineField(m.focus) != nil
}

func (m *Model) inlineField(id string) *textinput.Model {
	w := &m.wizard
	if w.Step != core.Source {
		return nil
	}
	switch id {
	case "setup.local":
		if w.LocalMode {
			return &w.Local
		}
	case "setup.version-input":
		if !w.LocalMode && w.Specific {
			return &w.Version
		}
	case "setup.prefix", "setup.proxy-url":
		if !w.LocalMode {
			return m.downloads.Field(strings.TrimPrefix(id, "setup."))
		}
	}
	return nil
}

func (m *Model) inlineInstallCompact(width int) bool {
	return width < 34 || m.width < frame.MinInstallColumns || dashboardGeometry(m.dashboardOptions()).Height < 6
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
	m.wizard.Focus = strings.TrimPrefix(m.focus, "setup.")
	return m.updateWizardInput(msg)
}

func (m *Model) blurInlineInput() {
	m.wizard.Local.Blur()
	m.wizard.Version.Blur()
	m.downloads.Prefix.Blur()
	m.downloads.Proxy.Blur()
}

func (m *Model) inlineCanInstall() bool {
	if m.busy || m.quitting || m.installPlatformUnavailable() || (m.wizard.Problem != "" && m.wizard.FailedKind != "save-network") || m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) {
		return false
	}
	w := m.wizard
	if w.Step == core.Confirm {
		return w.Plan.BlockedReason == ""
	}
	if w.Step != core.Source {
		return false
	}
	if w.LocalMode {
		return filepath.IsAbs(strings.TrimSpace(w.Local.Value()))
	}
	if m.snapshot.ReleaseDownloadDiagnostic != nil || m.downloads.Route().ValidateForSave() != nil {
		return false
	}
	if w.Specific {
		return strings.TrimSpace(w.Version.Value()) != ""
	}
	return w.UpdateCheck.LatestVersion != "" || m.downloads.Changed()
}

func (m *Model) inlineInstallHint() string {
	if m.inlineInstallCompact(dashboardBodyWidth(m.dashboardOptions())) && m.job != "install" {
		return m.tr("navigation.hints.back")
	}
	if m.inlineInputActive() {
		if m.focus == "setup.prefix" || m.focus == "setup.proxy-url" {
			return m.controlActionHelp(m.tr("dashboard.setup.finishAddress"))
		}
		if m.wizard.Problem != "" && (m.wizard.FailedKind == "resolve" || m.wizard.FailedKind == "prepare") {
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
	if w.ReadingStatus() {
		return m.tr("navigation.content")
	}
	if w.Step == core.Installing {
		if m.focus == "content" {
			return m.tr("dashboard.setup.progressBrowseHint", m.installCancelLabel(w))
		}
		return m.tr("dashboard.setup.progressHint", m.installCancelLabel(w))
	}
	if w.Step == core.Result {
		switch m.focus {
		case "setup.import":
			if !m.busy && m.canImportAfterInstall() {
				return m.controlActionHelp(m.tr("dashboard.setup.importSubscription"))
			}
		case "setup.geo-details":
			if w.Details {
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
	if key == "esc" && m.wizard.ReadingStatus() {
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
				if err := m.downloads.Route().ValidateForSave(); err != nil {
					m.downloadFieldError(err)
					m.wizard.FailedKind = "save-network"
					return true, nil
				}
				m.blurInlineInput()
				m.focus, m.wizard.Focus = "setup.install", "install"
				m.revealContentFocus()
				return true, nil
			}
			if m.wizard.Problem != "" && (m.wizard.FailedKind == "prepare" || m.wizard.FailedKind == "resolve") {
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
		m.openDownloads()
		return true, nil
	}
	if m.job != "install" && (key == "a" || key == "b" || key == "i") {
		if m.busy {
			m.abortLookup()
		}
		m.wizard.InstallRequested = false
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
			m.completedInstall.Details = !m.completedInstall.Details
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
				m.completedInstall.StartRequest = m.id
				m.completedInstall.StartError = ""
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
	w.Focus = action
	if m.installPlatformUnavailable() && w.Step != core.Installing {
		return nil
	}
	if m.job == "install" {
		if action == "details" && !w.ReadingStatus() {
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
		if w.Step == core.Source {
			m.openPageSelectionMenu("overview", id, m.installSelect(id))
		}
	case "back":
		if w.Step != core.Confirm {
			return nil
		}
		return m.beginInlineInstall(w.LocalMode, true)
	case "done":
		if w.Step != core.Result {
			return nil
		}
		if w.Problem != "" {
			w.Transfers = core.Transfers{}
			m.returnToInstallForm()
			break
		}
		w.Inline = false
		m.failure, m.message = "", ""
		m.scroll = 0
		m.blurInlineInput()
		m.returnToNavigation()
	case "job-route":
		if w.Step == core.Result && w.Problem != "" && !w.LocalMode {
			m.openDownloads()
		}
	case "network":
		m.openDownloads()
	case "change-route":
		if w.FailedKind == "install-check" {
			w.Focus, m.focus = "method", "setup.method"
			m.revealContentFocus()
		}
	case "choose-file":
		if w.FailedKind == "install-check" {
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
			if w.Step == core.Source && !w.LocalMode && m.downloads.Changed() {
				m.stopInlineVersionCheck()
				w.InstallRequested = true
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
	kind := widget.ButtonSecondary
	if action == "details" {
		kind = widget.ButtonText
	}
	value := widget.ButtonWithin(d.width, label, widget.ButtonOptions{Kind: kind, Surface: theme.Panel,
		Focused: d.model.pagePointer.Keyboard(d.model.focus) == id, Hovered: d.model.hover == id, Plain: d.model.lowColor()})
	row := len(d.Lines)
	d.Lines = append(d.Lines, layout.Crop(value, d.width))
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: row, W: min(d.width, ansi.StringWidth(value)), H: 1})
}

func (d *inlineInstallDocument) buttons(buttons ...modal.Action) {
	d.Append(d.buttonGroup(buttons, false))
}

func (d *inlineInstallDocument) buttonGroup(buttons []modal.Action, footer bool) layout.Block {
	room := d.width
	row := make([]widget.ButtonSpec, len(buttons))
	for i, button := range buttons {
		id := "setup." + button.ID
		primary := false
		if i == len(buttons)-1 {
			switch button.ID {
			case "install", "retry", "start", "refresh", "import":
				primary = true
			case "resolve":
				// Error recovery uses this group; the ordinary Check again uses control.
				primary = d.model.wizard.Problem != ""
			}
		}
		kind := widget.ButtonSecondary
		if primary {
			kind = widget.ButtonPrimary
		} else if footer {
			kind = widget.ButtonText
		}
		blocked := button.ID == "install" && !d.model.inlineCanInstall() || d.model.wizard.Cancelling && button.ID == "cancel" ||
			(button.ID == "start" || button.ID == "refresh" || button.ID == "import") && d.model.busy || button.ID == "done" && d.model.startingInstalledCore()
		compact := button.ID == "change-route" || button.ID == "choose-file" || button.ID == "resolve"
		options := widget.ButtonOptions{
			Kind: kind, Surface: theme.Panel, Compact: compact, Focused: !blocked && d.model.pagePointer.Keyboard(d.model.focus) == id, Hovered: d.model.hover == id,
			Disabled: blocked && !d.model.busy, Busy: blocked && d.model.busy, Plain: d.model.lowColor(),
		}
		if button.ID == "install" && d.model.wizard.Step == core.Source {
			options.Compact = true
			options.Width = max(d.model.installLabelWidth("wizard.download_install"), d.model.installLabelWidth("dashboard.setup.installLocal"))
			source, route := d.model.wizard.SourceWidths(d.model.installLabelWidth("dashboard.setup.file"))
			room -= source + route + 2 // Keep both fields and their gaps on the same line.
		}
		row[i] = widget.ButtonSpec{ID: id, Label: button.Label, Options: options}
	}
	var group layout.Block
	line := ""
	for _, button := range widget.FitButtons(room, row...) {
		label := layout.Crop(widget.Button(button.Label, button.Options), d.width)
		width := ansi.StringWidth(label)
		if line != "" && ansi.StringWidth(line)+width > d.width {
			group.Lines = append(group.Lines, line)
			line = ""
		}
		if footer && (button.Options.Kind == widget.ButtonPrimary || button.ID == "setup.details") {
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
	height := dashboardGeometry(o).Height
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

func (d *inlineInstallDocument) buildPanel(o dashboardOptions, w core.Model, width int) {
	m := d.model
	title := m.tr("dashboard.overview.service")
	inset := 2
	if w.Step == core.Source {
		title = m.tr("dashboard.setup.coreTitle")
	}
	if d.illustrated {
		inset = installPanelInset(width)
	} else if w.Step == core.Source {
		width = min(width, 72)
		if width == 72 {
			inset = 3
		}
	}
	d.width = width
	if m.inlineInstallCompact(width) {
		if reason := corestatus.InstallIssue(m.snapshot, m.locale); w.Step == core.Source && reason != "" {
			d.heading(layout.Crop(title, width), "", theme.Background, w, o.Now)
			d.line(reason, theme.Warning)
			return
		}
		status, _, color := headerCoreState(o)
		if w.Installed() {
			d.installHeader(w, o, title, theme.Background)
			row := m.transferView().Row(w, "Mihomo", o.Now)
			status, color = row.State, row.StateColor
		} else {
			d.heading(layout.Crop(title, width), "", theme.Background, w, o.Now)
		}
		d.Lines = append(d.Lines,
			layout.Crop(theme.Render("Mihomo   ", theme.Foreground, theme.Background, false)+theme.Render(status, color, theme.Background, false), width),
			theme.Render(layout.Crop(m.tr("wizard.enlarge"), width), theme.Foreground, theme.Background, false),
		)
		if w.ReadingStatus() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(m.tr("dashboard.setup.readingStatus"), width), theme.Muted, theme.Background, false))
		} else if w.Step == core.Installing && !w.Installed() {
			d.Lines = append(d.Lines, theme.Render(layout.Crop(m.transferView().Phase(w), width), theme.Muted, theme.Background, false))
		}
		return
	}
	d.width = max(1, width-2*inset)
	if d.roomy {
		d.space()
	}
	if d.illustrated {
		if steps := m.installSteps(d.width, w.Installed()); steps != "" {
			d.Lines = append(d.Lines, steps, "")
			if d.roomy {
				d.space()
			}
		}
	}
	d.statusRow = len(d.Lines)
	if w.Step != core.Source {
		d.installHeader(w, o, title, theme.Panel)
		resultGap := w.Step == core.Result && (w.Problem != "" || w.Result.GeoData == nil && !d.floating())
		if d.roomy || !d.illustrated || resultGap {
			d.space()
		}
	}
	switch w.Step {
	case core.Installing, core.Result:
		d.installJob(w, o.Now)
	case core.Confirm:
		// An external installation can appear after the initial snapshot. Its
		// replacement still requires the same reviewed plan as core management.
		buttons := []modal.Action{{ID: "back", Label: m.tr("wizard.back")}}
		if w.Plan.BlockedReason != "" {
			d.line(layout.Clean(m.locale.Diagnostic(w.Plan.BlockedReason, w.Plan.BlockedDiagnostic)), theme.Error)
		} else {
			if w.Plan.ExistingVersion != "" {
				d.line(m.tr("wizard.replace_summary"), theme.Warning)
				d.line(w.Plan.ExistingVersion+" → "+w.Plan.Release.Version, theme.Foreground)
			}
			buttons = append(buttons, modal.Action{ID: "install", Label: m.tr("wizard.install")})
		}
		d.buttons(buttons...)
	case core.Source:
		d.installOptions(o, title)
	}
	if d.roomy {
		d.space()
	}
	d.Lines = widget.Panel(d.Lines, width, len(d.Lines)+2, inset, o.Dim)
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
