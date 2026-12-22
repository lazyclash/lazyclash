package core

import (
	"runtime"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (d *builder) installOptions(title string) {
	w := d.Model
	state, color := d.Status, d.StatusColor
	preparing := d.Preparing != ""
	if preparing && d.Floating() {
		state, color = d.Preparing, theme.Muted
	}
	heading := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.PageTitleForeground, theme.Panel, d.Controls.Dim)
	status := theme.Render(state, color, theme.Panel, d.Controls.Dim)
	d.Lines = append(d.Lines, layout.Pair(heading, status, d.width))
	if reason := d.Issue; reason != "" {
		d.Blank()
		d.line(reason, theme.Warning)
		return
	}
	osName := runtime.GOOS
	if osName == "linux" {
		osName = "Linux"
	}
	platform := osName + " / " + release.RecommendedVariant() + " · " + corestatus.ManagerLabel(d.Locale, d.Snapshot.Capabilities)
	if d.Illustrated && ansi.StringWidth(platform) > d.width {
		platform = strings.Replace(platform, " / ", "/", 1)
	}
	if purpose := d.Locale.T("dashboard.setup.purpose"); d.Illustrated && ansi.StringWidth(platform+purpose)+3 <= d.width {
		platform = layout.Pair(platform, purpose, d.width)
	}
	d.line(platform, theme.Muted)
	if d.roomy || !d.Illustrated {
		d.Blank()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
	if err := d.Snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.line(layout.Clean(d.Locale.Error(err)), theme.Warning)
		d.Blank()
	}
	d.installFields()
	if !w.LocalMode && !w.Specific {
		failed := w.FailedKind == "install-check" && w.Problem != ""
		if failed {
			notice := builder{SetupView: d.SetupView, width: d.width - 1}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+d.Locale.T("dashboard.setup.versionCheckFailed"), theme.Warning)
			notice.Blank()
			notice.buttons(
				modal.Action{ID: "change-route", Label: d.Locale.T("dashboard.setup.changeRoute")},
				modal.Action{ID: "choose-file", Label: d.Locale.T("dashboard.setup.chooseFile")},
				modal.Action{ID: "resolve", Label: d.Locale.T("wizard.retry")},
			)
			marker := layout.Block{Lines: make([]string, len(notice.Lines))}
			for i := range marker.Lines {
				marker.Lines[i] = theme.Render("▌", theme.Warning, theme.Panel, false)
			}
			d.Blank()
			d.Append(widget.Join(0, marker, notice.Block))
		} else if !d.Busy && !d.RouteChanged && !d.Form.Checking && w.UpdateCheck.LatestVersion == "" && w.Problem == "" {
			d.control("resolve", d.Locale.T("wizard.version.check_again"))
		}
	}
	if preparing && !d.Floating() {
		d.line(d.Preparing, theme.Muted)
	}
	if w.Problem != "" && w.FailedKind != "install-check" {
		d.line(layout.Clean(w.Problem), theme.Error)
		if w.FailedKind != "save-network" {
			var actions []modal.Action
			if !w.LocalMode {
				actions = append(actions, modal.Action{ID: "network", Label: d.Locale.T("dashboard.setup.changeRoute")})
			}
			d.buttons(append(actions, modal.Action{ID: "resolve", Label: d.Locale.T("wizard.retry")})...)
		}
	}
	if w.InstallCancelled {
		d.Blank()
		d.line(d.Locale.T("dashboard.setup.installCancelled"), theme.Muted)
	}
}

func (d *builder) installFields() {

	label := d.Locale.T("wizard.download_install")
	if d.Model.LocalMode {
		label = d.Locale.T("dashboard.setup.installLocal")
	}
	action := builder{SetupView: d.SetupView, width: d.width}
	action.buttons(modal.Action{ID: "install", Label: label})
	form := d.Form
	form.Width = d.width
	form.Controls.Dim, form.Compact = d.Controls.Dim, d.Illustrated
	d.Append(form.render(action.Block))
}
