package core

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (d *builder) setupSteps(width int) string {
	brand := ""
	if d.Wordmark != "" && width >= 76 {
		brand = d.Wordmark + theme.Render("    │    ", theme.Divider, theme.Panel, d.Controls.Dim)
	}
	return brand + d.Steps(width-ansi.StringWidth(brand), d.Model.Installed())
}

// A wide terminal can display the form and the actual host information
// side by side. Only the left column contains keyboard controls.
func (d *builder) buildWide(width, height int) {
	const inset, gap = 3, 2
	// Keep the longest English phase and the elapsed clock together.
	// At the breakpoint, the help column yields space before the controls do.
	const minForm = 64 + 2*inset
	d.Panel.W = min(188, max(minForm+gap+34, width-2*(width/20)))
	d.Panel.X = (width - d.Panel.W) / 2
	side := min(60, d.Panel.W*3/8, d.Panel.W-minForm-gap)
	main := d.Panel.W - side - gap
	d.width = main - 2*inset
	d.wideRows = min(23, height-10)
	steps := d.setupSteps(d.Panel.W - 2*inset)
	top := widget.Panel([]string{steps}, d.Panel.W, 3, inset, d.Controls.Dim)
	top = append(top, "")
	if d.roomy {
		top = append(top, "")
	}
	d.Blank()
	d.StatusRow = len(d.Lines)
	if d.Model.Step == Source {
		d.installOptions(d.Locale.T("dashboard.setup.coreTitle"))
	} else {
		d.installHeader(d.Locale.T("dashboard.overview.service"), theme.Panel)
		d.Blank()
		d.installJob()
	}
	left := widget.Panel(d.Lines, main, d.wideRows+2, inset, d.Controls.Dim)
	marker := theme.Render("▎", theme.PageTitleMarker, theme.Panel, d.Controls.Dim)
	layout.PutRows(left, inset-2, d.StatusRow+1, marker, main)
	d.offsetControls(d.Panel.X+inset, len(top)+1)
	right := d.sidePanel(side, len(left), inset)
	d.Lines = top
	for i, line := range left {
		d.Lines = append(d.Lines, line+strings.Repeat(" ", gap)+right[i])
	}
	d.Panel.H = len(d.Lines)
}

func (d *builder) sidePanel(width, height, inset int) []string {
	h := 8
	if d.roomy {
		h++
	}
	side := builder{SetupView: d.SetupView, width: width - 2*inset}
	side.Blank()
	side.line(lipgloss.NewStyle().Bold(true).Render(d.Locale.T("dashboard.setup.profilesTitle")), theme.PageTitleForeground)
	side.Blank()
	side.line(d.Locale.T("dashboard.setup.profilesHint"), theme.Foreground)
	banner := widget.Panel(side.Lines, width, h, inset, d.Controls.Dim)
	side.Lines = nil
	banner = append(banner, "")
	if height-len(banner) >= 14 {
		side.Blank()
	}
	side.line(lipgloss.NewStyle().Bold(true).Render(d.Locale.T("dashboard.setup.environment")), theme.PageTitleForeground)
	side.Blank()
	side.line(d.Locale.T("wizard.platform"), theme.Muted)
	side.line(platformName(), theme.Foreground)
	side.Blank()
	side.line(d.Locale.T("dashboard.setup.manager"), theme.Muted)
	side.line(corestatus.ManagerLabel(d.Locale, d.Snapshot.Capabilities), theme.Foreground)
	note := d.Locale.T("dashboard.setup.networkNote")
	// Align the divider with the action row. Two lines fit the longer English note.
	for len(side.Lines)+6 < height-len(banner) {
		side.Blank()
	}
	side.line(strings.Repeat("─", side.width), theme.Divider)
	side.Blank()
	side.line(note, theme.Muted)
	return append(banner, widget.Panel(side.Lines, width, height-len(banner), inset, d.Controls.Dim)...)
}

func (d *builder) wideFooter(actions layout.Block) {
	for len(d.Lines)+len(actions.Lines)+3 < d.wideRows {
		d.Blank()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
	d.Blank()
	d.Append(actions)
	d.Blank()
}
