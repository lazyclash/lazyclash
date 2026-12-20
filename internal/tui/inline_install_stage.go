package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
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
		sign, color := m.icons().Prefix(components.IconOff), theme.Muted
		if done[i] {
			sign, color = m.icons().Prefix(components.IconCheck), theme.Success
		} else if active {
			sign, color, active = m.icons().Prefix(components.IconOn), theme.Accent, false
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

func (d *inlineInstallDocument) archiveSummary(w wizardState, core installTransferRow) {
	label := core.name
	if version := layout.Clean(w.plan.Release.Version); version != "" {
		label += "  " + theme.Render(version, theme.Muted, theme.Panel, false)
	}
	metric, color := core.rate, theme.Accent
	if core.detail != "" {
		metric, color = core.detail, core.detailColor
	}
	d.Lines = append(d.Lines, layout.Pair(label, theme.Render(metric, color, theme.Panel, false), d.width))
	state := theme.Render(core.state, core.stateColor, theme.Panel, false)
	// Keep a fixed track across percentages, staging and failure.
	reserve := max(d.model.installTransferStateWidth(), ansi.StringWidth(state))
	bar := d.model.downloadBar(d.width-reserve-1, theme.Panel, components.ProgressStrip)
	if bar.Style == components.ProgressStrip {
		core.meterColor, bar.GradientEnd = "#43cdec", "#a9b9ff"
		if d.model.effectiveTheme() == preferences.ThemeLight {
			core.meterColor, bar.GradientEnd = theme.MistBlue, "#484c99"
		}
	}
	d.Lines = append(d.Lines, layout.Pair(core.progress(bar), state, d.width))
	route := ""
	if !w.localMode && w.plan.Local == "" {
		route = d.model.tr("wizard.method." + w.cfg.Normalized().Method)
	}
	metadata := core.size
	if route != "" && ansi.StringWidth(metadata+route+core.eta)+5 <= d.width {
		if metadata != "" {
			metadata += " · "
		}
		metadata += route
	}
	d.Lines = append(d.Lines, theme.Render(layout.Pair(metadata, core.eta, d.width), theme.Muted, theme.Panel, false))
}

func (d *inlineInstallDocument) geoSummary(core installTransferRow, files []installTransferRow, summary string) {
	const gap = "   "
	width := (d.width - len(gap)) / 2
	// Align all four tracks, including when a percentage becomes a word.
	const nameWidth = 14
	bar := d.model.downloadBar(width-nameWidth-d.model.installTransferStateWidth()-1, theme.Panel, components.ProgressStrip)
	// Both summaries occupy three rows. Rounded tracks need the middle
	// row as a gutter, so put the count beside the installed status.
	count := "GeoData  " + theme.Render(summary, theme.Muted, theme.Panel, false)
	countWidth := ansi.StringWidth(count)
	slot := d.headerGap
	separate := bar.Width >= 4 && bar.Style == components.ProgressRounded && d.model.height >= 24 && slot.W >= countWidth
	if separate {
		layout.PutRows(d.Lines, slot.X+(slot.W-countWidth)/2, slot.Y, count, d.width)
	} else {
		if bar.Style == components.ProgressRounded {
			bar.Style = components.ProgressStrip
		}
		label := core.name + "  " + theme.Render(core.state, core.stateColor, theme.Panel, false)
		d.Lines = append(d.Lines, layout.Pair(label, count, d.width))
	}
	cell := func(file installTransferRow) string {
		status := theme.Render(file.state, file.stateColor, theme.Panel, false)
		name := file.name
		if bar.Width >= 4 {
			name = layout.Pad(name, nameWidth) + file.progress(bar)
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
