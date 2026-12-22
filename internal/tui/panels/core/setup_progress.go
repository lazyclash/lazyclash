package core

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/internal/shortcuts"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (d *builder) installHeader(title, surface string) {
	w, status := d.Model, d.Status
	switch {
	case w.Step == Installing && w.Installed():
		status = d.Locale.T("dashboard.sidebar.installed")
	case w.ReadingStatus():
		status = d.Locale.T("model.refreshing")
	case w.Step == Installing:
		status = d.TransferView.Phase(w)
		if !w.Cancelling {
			status = theme.Render("·", theme.Warning, surface, false) + " " + status
		}
	case w.Step == Result && w.Problem != "":
		status = theme.Render(d.Icons.Glyph(widget.IconClose), theme.Error, surface, false) + d.Icons.LeadingGap() + d.Locale.T("wizard.incomplete")
	}
	d.heading(lipgloss.NewStyle().Bold(true).Render(title), theme.Render(status, theme.Muted, surface, false), surface)
}

func (d *builder) heading(title, status, surface string) {
	w := d.Model
	left := title
	if status != "" {
		left += "  " + status
	}
	left = theme.Render(left, theme.Foreground, surface, false)
	if w.Step != Installing && w.Step != Result {
		d.Lines = append(d.Lines, strings.Split(layout.Wrap(left, d.width), "\n")...)
		return
	}
	clock := d.TransferView.elapsed(w, d.Now, d.width)
	x := d.width - ansi.StringWidth(clock)
	clockWidth := max(ansi.StringWidth(clock), ansi.StringWidth(d.Locale.T("dashboard.setup.elapsed", "99:59:59")))
	// Reserve the wrapped rows before the clock for the whole transfer. These
	// are the longest phase, cancellation and result headings in the supported locales.
	headings := []string{left}
	if surface == theme.Panel {
		headings = append(headings,
			title+"  · "+StageLabel(d.Locale, "extract"),
			title+"  "+d.Locale.T("wizard.cancelling_progress"),
			title+"  "+d.Icons.Prefix(widget.IconClose)+d.Locale.T("wizard.incomplete"))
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
			d.Blank()
		}
		left = ""
	}
	// Only the space outside the longest clock is available to the file count.
	start := ansi.StringWidth(left) + 2
	d.headerGap = layout.Region{X: start, Y: len(d.Lines), W: max(0, d.width-clockWidth-2-start), H: 1}
	d.Clock = Clock{X: x, Y: len(d.Lines), Label: clock}
	d.Lines = append(d.Lines, layout.Pair(left, theme.Render(clock, theme.Muted, surface, false), d.width))
}

// A single grid keeps columns aligned across the core and GeoData groups.
func (d *builder) transferRows() (missingGeo bool) {
	w := d.Model
	names := []string{"Mihomo"}
	if (w.Plan.Operation == "install" || w.Transfers.GeoStarted || w.Result.GeoData != nil) && w.Plan.Local == "" && !w.LocalMode {
		names = append(names, app.DefaultGeoFiles()...)
	}
	for _, file := range w.Transfers.Files {
		if !slices.Contains(names, file.Name()) {
			names = append(names, file.Name())
		}
	}

	rows := make([]TransferRow, len(names))
	ready := 0
	for i, name := range names {
		rows[i] = d.TransferView.Row(w, name, d.Now)
		if i > 0 && rows[i].Ready {
			ready++
		}
	}
	files := rows[1:]
	summary := d.Locale.T("dashboard.setup.geoReady", ready, len(files))
	if d.Guided {
		switch {
		case w.Step == Installing && w.Transfers.GeoStarted && len(files) > 0:
			d.geoSummary(rows[0], files, summary)
			return ready < len(files)
		case w.Step == Installing || w.Problem != "":
			d.archiveSummary(rows[0])
			return false
		case len(files) == 0 || ready == len(files):
			archive := rows[0]
			name := archive.Name + "  " + theme.Render(layout.Clean(w.Result.InstalledVersion), theme.Muted, theme.Panel, false)
			status := theme.Render(archive.Size, theme.Muted, theme.Panel, false) + "  " + theme.Render(archive.State, archive.StateColor, theme.Panel, false)
			d.Lines = append(d.Lines, layout.Pair(name, status, d.width))
			if len(files) > 0 {
				d.completedGeoFiles(summary, files)
			}
			return false
		}
	}
	bar := d.Bar
	grid := d.TransferView.grid(d.width, rows, !w.LocalMode && w.Plan.Local == "", bar)
	d.Lines = grid.append(d.Lines, rows[0])
	if len(files) == 0 {
		return false
	}

	title := lipgloss.NewStyle().Bold(true).Render("GeoData")
	if w.Step == Result && w.Problem == "" && w.Result.GeoData != nil && !w.Result.GeoData.Cancelled && ready == len(files) {
		d.completedGeoFiles(summary, files)
		return false
	}
	if w.Step == Installing && !w.Cancelling && slices.ContainsFunc(w.Transfers.Files, func(f File) bool {
		return f.Stage == "geodata" && f.FileStatus == "" && (f.Total <= 0 || f.Downloaded < f.Total)
	}) {
		active := d.Locale.T("dashboard.setup.downloading") + " · " + summary
		if ansi.StringWidth(title+"  "+active) <= d.width {
			summary = active
		}
	}
	d.line(title+"  "+theme.Render(summary, theme.Muted, theme.Panel, false), theme.Foreground)
	d.Blank()
	for _, file := range files {
		d.Lines = grid.append(d.Lines, file)
	}
	return ready < len(files)
}

// At completion the name, final size and checkmark fit on a single row per file.
func (d *builder) completedGeoFiles(summary string, files []TransferRow) {
	w := d.Model
	const id = "setup.geo-details"
	marker := d.Icons.Prefix(widget.DisclosureIcon(w.Details))
	label := widget.Button(marker+"GeoData "+summary, widget.ButtonOptions{
		Kind: widget.ButtonText, Surface: theme.Panel, Compact: true, Plain: d.Controls.Plain,
		Focused: d.Controls.KeyboardFocus() == id, Hovered: d.Controls.Hover == id,
	})
	d.Targets = append(d.Targets, layout.Region{ID: id, Y: len(d.Lines), W: d.width, H: 1})
	d.Lines = append(d.Lines, layout.Crop(label, d.width))
	if w.Details {
		for _, file := range files {
			d.line(file.completedLine(d.width), theme.Foreground)
		}
	}
}

func (d *builder) installJob() {
	w := d.Model
	missingGeo := d.transferRows()
	var actions []modal.Action
	switch {
	case w.ReadingStatus():
		d.jobDivider(1)
		d.line(d.Locale.T("dashboard.setup.readingStatus"), theme.Muted)
		return
	case w.Step == Installing:
		actions = []modal.Action{{ID: "cancel", Label: d.Model.CancelLabel(d.Locale)}}
		if d.Guided || w.Details && d.GuideAvailable {
			actions = append(actions, modal.Action{ID: "details", Label: d.disclosure()})
		}
	case w.Problem != "":
		d.Blank()
		d.line(layout.Clean(w.Problem), theme.Warning)
		actions = []modal.Action{{ID: "done", Label: d.Locale.T("dashboard.setup.backToInstall")}}
		if !w.LocalMode {
			actions = append(actions, modal.Action{ID: "job-route", Label: d.Locale.T("dashboard.setup.changeRoute")})
		}
		actions = append(actions, modal.Action{ID: "retry", Label: d.Locale.T("wizard.retry")})
	default:
		geo := w.Result.GeoData
		if geo == nil {
			if !d.Floating() {
				d.Blank()
			}
			d.line(d.Locale.T("dashboard.setup.installed"), theme.Foreground)
		}
		if geo != nil && geo.Warning != "" {
			d.Blank()
			d.line(layout.Clean(d.Locale.Diagnostic(geo.Warning, geo.Diagnostic)), theme.Warning)
		}
		if missingGeo && geo != nil && (len(geo.Failed) > 0 || geo.Cancelled || geo.Warning != "") {
			d.Blank()
			d.line(d.Locale.T("dashboard.setup.geoIncomplete"), theme.Muted)
		}
		if !d.Fresh {
			d.Blank()
			d.line(d.Locale.T("dashboard.setup.refreshFailed"), theme.Warning)
		}
		if w.StartError != "" {
			d.Blank()
			d.line(layout.Clean(w.StartError), theme.Warning)
		}
		actions = []modal.Action{{ID: "done", Label: d.Locale.T("dashboard.setup.viewOverview")}}
		switch d.ResultAction() {
		case "start":
			label := d.Locale.T("dashboard.action.start")
			if d.Starting {
				label = d.Locale.T("dashboard.status.starting")
			} else if d.Guided && d.CanImport() && !w.Details && w.StartError == "" {
				d.Blank()
				d.line(d.Locale.T("dashboard.setup.nextStep"), theme.Foreground)
			}
			actions = append(actions, modal.Action{ID: "start", Label: label})
		case "refresh":
			actions = append(actions, modal.Action{ID: "refresh", Label: d.Locale.T("header.refresh")})
		}
		if d.CanImport() {
			actions = append(actions, modal.Action{ID: "import", Label: d.Locale.T("dashboard.setup.importSubscription")})
		}
	}

	footer := d.buttonGroup(actions, true)
	if d.wideRows != 0 {
		if w.Step == Installing && !w.Cancelling && d.Chart.W == 0 {
			d.Blank()
			d.line(strings.Repeat("─", d.width), theme.Divider)
			d.Blank()
			if w.Transfers.GeoStarted {
				d.line(d.Locale.T("dashboard.setup.geoHelp"), theme.Muted)
			} else {
				key := "wizard.verification.download"
				if w.LocalMode || w.Plan.Local != "" {
					key = "wizard.local.verification"
				}
				d.line(d.Locale.T(key), theme.Muted)
			}
		}
		d.wideFooter(footer)
		return
	}
	d.jobDivider(len(footer.Lines))
	d.Append(footer)
}

// Keep the actions at the same height as the source form while the
// summary changes from a transfer to verification, GeoData and result.
func (d *builder) jobDivider(footerRows int) {
	if d.Guided {
		// The clock can wrap below the title. Anchor to that reserved row
		// so the chart can disappear without moving the elapsed time.
		rows := 9
		if d.roomy {
			rows += 2
		}
		for len(d.Lines)+1+footerRows < d.Clock.Y+rows {
			d.Blank()
		}
	} else {
		d.Blank()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
}

func (d *builder) archiveSummary(archive TransferRow) {
	w := d.Model
	label := archive.Name
	if version := layout.Clean(w.Plan.Release.Version); version != "" {
		label += "  " + theme.Render(version, theme.Muted, theme.Panel, false)
	}
	metric, color := archive.Rate, theme.Accent
	if archive.Detail != "" {
		metric, color = archive.Detail, archive.DetailColor
	}
	d.Lines = append(d.Lines, layout.Pair(label, theme.Render(metric, color, theme.Panel, false), d.width))
	state := theme.Render(archive.State, archive.StateColor, theme.Panel, false)
	// Keep a fixed track across percentages, staging and failure.
	reserve := max(d.TransferView.stateWidth(), ansi.StringWidth(state))
	bar := d.Bar
	bar.Width = d.width - reserve - 1
	if bar.Style == widget.ProgressStrip {
		archive.MeterColor, bar.GradientEnd = "#43cdec", "#a9b9ff"
		if d.Light {
			archive.MeterColor, bar.GradientEnd = theme.MistBlue, "#484c99"
		}
	}
	d.Lines = append(d.Lines, layout.Pair(archive.Progress(bar), state, d.width))
	route := ""
	if !w.LocalMode && w.Plan.Local == "" {
		route = d.Locale.T("wizard.method." + d.Method)
	}
	metadata := archive.Size
	if route != "" && ansi.StringWidth(metadata+route+archive.ETA)+5 <= d.width {
		if metadata != "" {
			metadata += " · "
		}
		metadata += route
	}
	d.Lines = append(d.Lines, theme.Render(layout.Pair(metadata, archive.ETA, d.width), theme.Muted, theme.Panel, false))
	if w.Step == Installing && w.Downloading() || w.Step == Result && w.FailedStage == "download" && !w.LocalMode && w.Plan.Local == "" {
		rows := 3
		if d.wideRows != 0 {
			d.Blank()
			rows = d.wideRows - 13
		} else if d.roomy {
			rows++
		}
		d.Chart = layout.Region{Y: len(d.Lines), W: d.width, H: rows}
		for range d.Chart.H {
			d.Blank()
		}
	}
}

func (d *builder) geoSummary(archive TransferRow, files []TransferRow, summary string) {
	const gap = "   "
	width := (d.width - len(gap)) / 2
	// Align all four tracks, including when a percentage becomes a word.
	const nameWidth = 14
	bar := d.Bar
	bar.Width = width - nameWidth - d.stateWidth() - 1
	// Both summaries occupy three rows. Rounded tracks need the middle
	// row as a gutter, so put the count beside the installed status.
	count := "GeoData  " + theme.Render(summary, theme.Muted, theme.Panel, false)
	countWidth := ansi.StringWidth(count)
	slot := d.headerGap
	separate := bar.Width >= 4 && bar.Style == widget.ProgressRounded && d.Tall && slot.W >= countWidth
	if separate {
		layout.PutRows(d.Lines, slot.X+(slot.W-countWidth)/2, slot.Y, count, d.width)
	} else {
		if bar.Style == widget.ProgressRounded {
			bar.Style = widget.ProgressStrip
		}
		label := archive.Name + "  " + theme.Render(archive.State, archive.StateColor, theme.Panel, false)
		d.Lines = append(d.Lines, layout.Pair(label, count, d.width))
	}
	cell := func(file TransferRow) string {
		status := theme.Render(file.State, file.StateColor, theme.Panel, false)
		name := file.Name
		if bar.Width >= 4 {
			name = layout.Pad(name, nameWidth) + file.Progress(bar)
		}
		return layout.Pair(name, status, width)
	}
	for i := 0; i < len(files); i += 2 {
		if i > 0 && separate {
			d.Blank()
		}
		row := cell(files[i])
		if i+1 < len(files) {
			row += gap + cell(files[i+1])
		}
		d.Lines = append(d.Lines, row)
	}
}

func (d *builder) disclosure() string {
	label := "dashboard.setup.details"
	if d.Model.Details {
		label = "dashboard.setup.summary"
	}
	return shortcuts.TransferDetails.Help().Key + "  " + d.Locale.T(label)
}
