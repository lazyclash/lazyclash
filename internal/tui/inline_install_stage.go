package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/prefs"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

// These are milestones, not navigation controls. Import is optional. A
// pre-existing configuration can already satisfy the middle milestone.
func (m *Model) installSteps(width int, installed bool) string {
	labels := []string{m.tr("dashboard.setup.stepInstall"), m.tr("dashboard.setup.stepProfile"), m.tr("dashboard.setup.stepStart")}
	configured := m.snapshotReady && !m.snapshotStale && profileview.HasSaved(m.snapshot.Profiles)
	running := installed && m.snapshotReady && !m.snapshotStale && installedCoreRunning(m.snapshot)
	done := []bool{installed, configured, running}
	active := !running
	remaining := width
	for i, label := range labels {
		sign, color := m.icons().Prefix(widget.IconOff), theme.Muted
		if done[i] {
			sign, color = m.icons().Prefix(widget.IconCheck), theme.Success
		} else if active {
			sign, color, active = m.icons().Prefix(widget.IconOn), theme.Accent, false
		}
		labels[i] = theme.Render(sign+label, color, theme.Panel, false)
		remaining -= ansi.StringWidth(labels[i])
	}
	if remaining < 4 {
		return ""
	}
	link := func(n int) string {
		return " " + theme.Render(strings.Repeat("─", n-2), theme.Divider, theme.Panel, false) + " "
	}
	return labels[0] + link(remaining/2) + labels[1] + link(remaining-remaining/2) + labels[2]
}

func (d *inlineInstallDocument) archiveSummary(w core.Model, archive core.TransferRow) {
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
	reserve := max(d.model.transferView().StateWidth(), ansi.StringWidth(state))
	bar := d.model.downloadBar(d.width-reserve-1, theme.Panel, widget.ProgressStrip)
	if bar.Style == widget.ProgressStrip {
		archive.MeterColor, bar.GradientEnd = "#43cdec", "#a9b9ff"
		if d.model.effectiveTheme() == prefs.ThemeLight {
			archive.MeterColor, bar.GradientEnd = theme.MistBlue, "#484c99"
		}
	}
	d.Lines = append(d.Lines, layout.Pair(archive.Progress(bar), state, d.width))
	route := ""
	if !w.LocalMode && w.Plan.Local == "" {
		route = d.model.tr("wizard.method." + d.model.downloads.Saved.Normalized().Method)
	}
	metadata := archive.Size
	if route != "" && ansi.StringWidth(metadata+route+archive.ETA)+5 <= d.width {
		if metadata != "" {
			metadata += " · "
		}
		metadata += route
	}
	d.Lines = append(d.Lines, theme.Render(layout.Pair(metadata, archive.ETA, d.width), theme.Muted, theme.Panel, false))
}

func (d *inlineInstallDocument) geoSummary(archive core.TransferRow, files []core.TransferRow, summary string) {
	const gap = "   "
	width := (d.width - len(gap)) / 2
	// Align all four tracks, including when a percentage becomes a word.
	const nameWidth = 14
	bar := d.model.downloadBar(width-nameWidth-d.model.transferView().StateWidth()-1, theme.Panel, widget.ProgressStrip)
	// Both summaries occupy three rows. Rounded tracks need the middle
	// row as a gutter, so put the count beside the installed status.
	count := "GeoData  " + theme.Render(summary, theme.Muted, theme.Panel, false)
	countWidth := ansi.StringWidth(count)
	slot := d.headerGap
	separate := bar.Width >= 4 && bar.Style == widget.ProgressRounded && d.model.height >= 24 && slot.W >= countWidth
	if separate {
		layout.PutRows(d.Lines, slot.X+(slot.W-countWidth)/2, slot.Y, count, d.width)
	} else {
		if bar.Style == widget.ProgressRounded {
			bar.Style = widget.ProgressStrip
		}
		label := archive.Name + "  " + theme.Render(archive.State, archive.StateColor, theme.Panel, false)
		d.Lines = append(d.Lines, layout.Pair(label, count, d.width))
	}
	cell := func(file core.TransferRow) string {
		status := theme.Render(file.State, file.StateColor, theme.Panel, false)
		name := file.Name
		if bar.Width >= 4 {
			name = layout.Pad(name, nameWidth) + file.Progress(bar)
		}
		return layout.Pair(name, status, width)
	}
	for i := 0; i < len(files); i += 2 {
		if i > 0 && separate {
			d.space()
		}
		row := cell(files[i])
		if i+1 < len(files) {
			row += gap + cell(files[i+1])
		}
		d.Lines = append(d.Lines, row)
	}
}

// A task has a prominent rounded track when the terminal can draw it.
// Existing inline and dialog layouts choose their own fallback.
func (m *Model) downloadBar(width int, surface string, fallback widget.ProgressStyle) widget.Progress {
	style := fallback
	if m.lowColor() {
		style = widget.ProgressThin
	} else if m.switchGlyphs.capsule() {
		style = widget.ProgressRounded
	}
	return widget.Progress{Style: style, Width: width, Surface: surface, FullColor: theme.Info, EmptyColor: theme.Divider}
}
