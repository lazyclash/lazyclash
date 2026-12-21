package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) startingInstalledCore() bool {
	return m.busy && m.completedInstall != nil && m.completedInstall.StartRequest == m.id
}

// Keep the completed transfer record, but choose the next action from the
// latest service observation. Start rechecks the same switch before acting.
func (m *Model) installResultAction() string {
	if m.startingInstalledCore() {
		return "start"
	}
	if !m.snapshotReady || m.snapshotStale || m.snapshot.ServiceError != "" {
		return "refresh"
	}
	control, status := corestatus.Control(m.snapshot, m.locale, "", false, false)
	if status == "?" {
		return "refresh"
	}
	if control.Toggle.Enabled() && !control.Toggle.On {
		return "start"
	}
	return "done"
}

func (m *Model) canImportAfterInstall() bool {
	return m.snapshotReady && !m.snapshotStale && m.snapshot.Installed
}

func (m *Model) installResultFocus() string {
	if m.canImportAfterInstall() {
		return "setup.import"
	}
	return "setup." + m.installResultAction()
}

func installedCoreRunning(s app.Snapshot) bool {
	return s.Installed && s.ServiceError == "" && s.Service.Active && s.Service.State == "active"
}

func (m *Model) reconcileInstallResult() {
	if m.completedInstall == nil {
		return
	}
	focused := m.inlineInstallFocused() && !m.feedbackDialogOpen()
	if m.snapshotReady && !m.snapshotStale && !m.snapshot.Installed {
		m.completedInstall = nil
		if focused {
			m.focus, m.scroll = "setup.install", 0
		}
		return
	}
	if !m.snapshotStale && installedCoreRunning(m.snapshot) {
		m.completedInstall.StartError = ""
	}
	if focused && m.focus == "setup.import" && !m.canImportAfterInstall() {
		m.focus = m.installResultFocus()
		m.revealContentFocus()
	}
	if focused && (m.focus == "setup.start" || m.focus == "setup.refresh") {
		action := "setup." + m.installResultAction()
		if m.focus != action {
			m.focus = action
			m.revealContentFocus()
		}
	}
}

func (m *Model) dismissInstallResult() {
	m.completedInstall = nil
	if m.page == "overview" && !m.feedbackDialogOpen() {
		m.scroll = 0
		if strings.HasPrefix(m.focus, "setup.") {
			m.returnToNavigation()
		}
	}
}

func (m *Model) finishInstallStart(v resultMsg) {
	w := m.completedInstall
	if w == nil || w.StartRequest == 0 || w.StartRequest != v.id {
		return
	}
	w.StartRequest = 0
	if v.actionSucceeded && v.snapshotErr != nil {
		// The result card already shows the failed read until a fresh status arrives.
		return
	}
	if v.err != nil {
		w.StartError = m.localizeError(v.err)
		return
	}
	s := m.snapshot
	if v.actionSucceeded && v.hasSnapshot && installedCoreRunning(s) {
		m.dismissInstallResult()
		return
	}
	w.StartError = m.tr("dashboard.setup.startUnconfirmed")
	if v.hasSnapshot && s.ServiceError != "" {
		w.StartError = m.locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic)
	}
	m.message, m.notification.warning = w.StartError, true
}

func (m *Model) returnToInstallForm() {
	w := &m.wizard
	w.Step, w.Focus = core.Source, "install"
	w.Problem, w.FailedKind, w.FailedStage = "", "", ""
	w.Cancelling, w.InstallRequested = false, false
	m.message, m.failure = "", ""
	m.focus, m.scroll = "setup.install", 0
	if !m.inlineInstallVisible() {
		m.returnToNavigation()
	}
}

func (d *inlineInstallDocument) installHeader(w core.Model, o dashboardOptions, title, surface string) {
	m := d.model
	status, _, _ := headerCoreState(o)
	switch {
	case w.Step == core.Installing && w.Installed():
		status = m.tr("dashboard.sidebar.installed")
	case w.ReadingStatus():
		status = m.tr("model.refreshing")
	case w.Step == core.Installing:
		status = m.transferView().Phase(w)
		if !w.Cancelling {
			status = theme.Render("·", theme.Warning, surface, false) + " " + status
		}
	case w.Step == core.Result && w.Problem != "":
		status = theme.Render(m.icons().Glyph(widget.IconClose), theme.Error, surface, false) + m.icons().LeadingGap() + m.tr("wizard.incomplete")
	}
	d.heading(lipgloss.NewStyle().Bold(true).Render(title), theme.Render(status, theme.Muted, surface, false), surface, w, o.Now)
}

func (d *inlineInstallDocument) heading(title, status, surface string, w core.Model, now time.Time) {
	left := title
	if status != "" {
		left += "  " + status
	}
	left = theme.Render(left, theme.Foreground, surface, false)
	if w.Step != core.Installing && w.Step != core.Result {
		d.Lines = append(d.Lines, strings.Split(layout.Wrap(left, d.width), "\n")...)
		return
	}
	clock := d.model.transferView().Elapsed(w, now, d.width)
	x := d.width - ansi.StringWidth(clock)
	clockWidth := max(ansi.StringWidth(clock), ansi.StringWidth(d.model.tr("dashboard.setup.elapsed", "99:59:59")))
	// Reserve the wrapped rows before the clock for the whole transfer. These
	// are the longest phase, cancellation and result headings in the supported locales.
	headings := []string{left}
	if surface == theme.Panel {
		headings = append(headings,
			title+"  · "+core.StageLabel(d.model.locale, "extract"),
			title+"  "+d.model.tr("wizard.cancelling_progress"),
			title+"  "+d.model.icons().Prefix(widget.IconClose)+d.model.tr("wizard.incomplete"))
	}
	rows := 0
	for _, heading := range headings {
		if ansi.StringWidth(heading)+2+clockWidth > d.width {
			rows = max(rows, 1+strings.Count(layout.Wrap(heading, d.width), "\n"))
		}
	}
	if rows > 0 {
		lines := strings.Split(layout.Wrap(left, d.width), "\n")
		d.Lines = append(d.Lines, lines...)
		for n := len(lines); n < rows; n++ {
			d.space()
		}
		left = ""
	}
	// Only the space outside the longest clock is available to the file count.
	start := ansi.StringWidth(left) + 2
	d.headerGap = layout.Region{X: start, Y: len(d.Lines), W: max(0, d.width-clockWidth-2-start), H: 1}
	d.clock = inlineInstallClock{x: x, y: len(d.Lines), label: clock}
	d.Lines = append(d.Lines, layout.Pair(left, theme.Render(clock, theme.Muted, surface, false), d.width))
}

func (m *Model) installCancelLabel(w core.Model) string {
	if w.Transfers.GeoStarted {
		return m.tr("dashboard.setup.cancelGeo")
	}
	return m.tr("dashboard.setup.cancelInstall")
}

// A single grid keeps columns aligned across the core and GeoData groups.
func (d *inlineInstallDocument) transferRows(w core.Model, now time.Time) (missingGeo bool) {
	names := []string{"Mihomo"}
	if (w.Plan.Operation == "install" || w.Transfers.GeoStarted || w.Result.GeoData != nil) && w.Plan.Local == "" && !w.LocalMode {
		names = append(names, app.DefaultGeoFiles()...)
	}
	for _, file := range w.Transfers.Files {
		if !slices.Contains(names, file.Name()) {
			names = append(names, file.Name())
		}
	}

	rows := make([]core.TransferRow, len(names))
	ready := 0
	for i, name := range names {
		rows[i] = d.model.transferView().Row(w, name, now)
		if i > 0 && rows[i].Ready {
			ready++
		}
	}
	files := rows[1:]
	summary := d.model.tr("dashboard.setup.geoReady", ready, len(files))
	if d.illustrated {
		switch {
		case w.Step == core.Installing && w.Transfers.GeoStarted && len(files) > 0:
			d.geoSummary(rows[0], files, summary)
			return ready < len(files)
		case w.Step == core.Installing || w.Problem != "":
			d.archiveSummary(w, rows[0])
			return false
		case len(files) == 0 || ready == len(files):
			archive := rows[0]
			name := archive.Name + "  " + theme.Render(layout.Clean(w.Result.InstalledVersion), theme.Muted, theme.Panel, false)
			status := theme.Render(archive.Size, theme.Muted, theme.Panel, false) + "  " + theme.Render(archive.State, archive.StateColor, theme.Panel, false)
			d.Lines = append(d.Lines, layout.Pair(name, status, d.width))
			if len(files) > 0 {
				d.completedGeoFiles(w, summary, files)
			}
			return false
		}
	}
	bar := d.model.downloadBar(0, theme.Panel, widget.ProgressStrip)
	grid := d.model.transferView().Grid(d.width, rows, !w.LocalMode && w.Plan.Local == "", bar)
	d.Lines = grid.Append(d.Lines, rows[0])
	if len(files) == 0 {
		return false
	}

	title := lipgloss.NewStyle().Bold(true).Render("GeoData")
	if w.Step == core.Result && w.Problem == "" && w.Result.GeoData != nil && !w.Result.GeoData.Cancelled && ready == len(files) {
		d.completedGeoFiles(w, summary, files)
		return false
	}
	if w.Step == core.Installing && !w.Cancelling && slices.ContainsFunc(w.Transfers.Files, func(f core.File) bool {
		return f.Stage == "geodata" && f.FileStatus == "" && (f.Total <= 0 || f.Downloaded < f.Total)
	}) {
		active := d.model.tr("dashboard.setup.downloading") + " · " + summary
		if ansi.StringWidth(title+"  "+active) <= d.width {
			summary = active
		}
	}
	d.line(title+"  "+theme.Render(summary, theme.Muted, theme.Panel, false), theme.Foreground)
	d.space()
	for _, file := range files {
		d.Lines = grid.Append(d.Lines, file)
	}
	return ready < len(files)
}

// At completion the name, final size and checkmark fit on a single row per file.
func (d *inlineInstallDocument) completedGeoFiles(w core.Model, summary string, files []core.TransferRow) {
	m := d.model
	const id = "setup.geo-details"
	marker := m.icons().Prefix(widget.DisclosureIcon(w.Details))
	label := widget.Button(marker+"GeoData "+summary, widget.ButtonOptions{
		Kind: widget.ButtonText, Surface: theme.Panel, Compact: true, Plain: m.lowColor(),
		Focused: m.pagePointer.Keyboard(m.focus) == id, Hovered: m.hover == id,
	})
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.width, H: 1})
	d.Lines = append(d.Lines, layout.Crop(label, d.width))
	if w.Details {
		for _, file := range files {
			d.line(file.CompletedLine(d.width), theme.Foreground)
		}
	}
}

func (d *inlineInstallDocument) installJob(w core.Model, now time.Time) {
	m := d.model
	missingGeo := d.transferRows(w, now)
	var actions []modal.Action
	switch {
	case w.ReadingStatus():
		if !d.illustrated {
			d.space()
		}
		d.line(strings.Repeat("─", d.width), theme.Divider)
		d.line(m.tr("dashboard.setup.readingStatus"), theme.Muted)
		return
	case w.Step == core.Installing:
		actions = []modal.Action{{ID: "cancel", Label: m.installCancelLabel(w)}}
		if d.illustrated || w.Details && m.installSceneAvailable() {
			actions = append(actions, modal.Action{ID: "details", Label: m.transferDisclosure(w)})
		}
	case w.Problem != "":
		d.space()
		d.line(layout.Clean(w.Problem), theme.Warning)
		actions = []modal.Action{{ID: "done", Label: m.tr("dashboard.setup.backToInstall")}}
		if !w.LocalMode {
			actions = append(actions, modal.Action{ID: "job-route", Label: m.tr("dashboard.setup.changeRoute")})
		}
		actions = append(actions, modal.Action{ID: "retry", Label: m.tr("wizard.retry")})
	default:
		geo := w.Result.GeoData
		if geo == nil {
			if !d.floating() {
				d.space()
			}
			d.line(m.tr("dashboard.setup.installed"), theme.Foreground)
		}
		if geo != nil && geo.Warning != "" {
			d.space()
			d.line(layout.Clean(m.locale.Diagnostic(geo.Warning, geo.Diagnostic)), theme.Warning)
		}
		if missingGeo && geo != nil && (len(geo.Failed) > 0 || geo.Cancelled || geo.Warning != "") {
			d.space()
			d.line(m.tr("dashboard.setup.geoIncomplete"), theme.Muted)
		}
		if !m.snapshotReady || m.snapshotStale {
			d.space()
			d.line(m.tr("dashboard.setup.refreshFailed"), theme.Warning)
		}
		if w.StartError != "" {
			d.space()
			d.line(layout.Clean(w.StartError), theme.Warning)
		}
		actions = []modal.Action{{ID: "done", Label: m.tr("dashboard.setup.viewOverview")}}
		switch m.installResultAction() {
		case "start":
			label := m.tr("dashboard.action.start")
			if m.startingInstalledCore() {
				label = m.tr("dashboard.status.starting")
			}
			actions = append(actions, modal.Action{ID: "start", Label: label})
		case "refresh":
			actions = append(actions, modal.Action{ID: "refresh", Label: m.tr("header.refresh")})
		}
		if m.canImportAfterInstall() {
			actions = append(actions, modal.Action{ID: "import", Label: m.tr("dashboard.setup.importSubscription")})
		}
	}

	// The completed summary is one line shorter. Let wrapped actions use
	// that line before taking any height from the sleeping cat.
	footer := d.buttonGroup(actions, true)
	if !d.illustrated || w.Step == core.Result && len(footer.Lines) == 1 {
		d.space()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
	d.Append(footer)
}

type wizardMsg struct {
	installCommitted bool
	updateCheck      app.CoreUpdateCheck
	upgradeResult    app.CoreUpgradeResult
	refreshError     error
	progress         download.Progress
	transfers        core.Transfers
	id               uint64
	kind             string
	release          release.Info
	plan             app.InstallPlan
	result           app.InstallResult
	snapshot         app.Snapshot
	hasSnapshot      bool
	err              error
}

type progressMsg struct {
	id        uint64
	progress  download.Progress
	transfers core.Transfers
}

type nextProgressMsg struct {
	progressMsg
	ctx     context.Context
	updates <-chan progressMsg
}

func waitProgress(ctx context.Context, updates <-chan progressMsg) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-ctx.Done():
			return nil
		case msg, ok := <-updates:
			if !ok {
				return nil
			}
			return nextProgressMsg{progressMsg: msg, ctx: ctx, updates: updates}
		}
	}
}

func (m *Model) advanceInstallProgress(v nextProgressMsg) tea.Cmd {
	if v.id == m.id && m.job == "install" {
		m.wizard.Progress = v.progress
		m.wizard.Transfers = v.transfers
		if m.wizard.ReadingStatus() {
			m.message = m.tr("dashboard.setup.readingStatus")
			if m.page == "overview" && (m.focus == "setup.cancel" || m.focus == "setup.details") {
				m.focus = "content"
			}
		} else {
			m.wizard.Logs = append(m.wizard.Logs, core.StageLabel(m.locale, v.progress.Stage)+": "+layout.Clean(m.localizeDetail(v.progress.Detail)))
			if len(m.wizard.Logs) > 80 {
				m.wizard.Logs = m.wizard.Logs[len(m.wizard.Logs)-80:]
			}
		}
		return waitProgress(v.ctx, v.updates)
	}
	return nil
}

func (m *Model) acceptWizardResult(v wizardMsg) tea.Cmd {
	if v.hasSnapshot {
		m.adoptSnapshot(v.snapshot)
	}
	cmd := m.handleInlineWizardResult(v)
	if v.kind == "install" || v.kind == "upgrade" {
		m.notification.operation.Context = m.tr("notification.install")
		if v.kind == "upgrade" {
			m.notification.operation.Context = m.tr("core_update.title")
		}
		m.notification.critical = diag.RequiresAttention(v.err)
		if !v.hasSnapshot && m.snapshotReady {
			m.markOperationStateUnknown()
		}
		if m.notification.critical || m.notification.retainDialog {
			m.notification.details = m.locale.Error(v.err)
			m.failure = m.localizeError(v.err)
		}
	}
	return cmd
}

func (m *Model) transferView() core.TransferView {
	return core.TransferView{Locale: m.locale, Icons: m.icons()}
}
