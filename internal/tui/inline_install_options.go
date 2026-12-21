package tui

import (
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/panels/core"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func (m *Model) applyInstallChoice(trigger, choice string) tea.Cmd {
	w := &m.wizard
	if !w.Inline || w.Step != core.Source || !m.pageSelectionMenuAvailable("overview") || choice == "" {
		return nil
	}
	control := m.installSelect(trigger)
	if control.Value == choice {
		return nil
	}
	m.blurInlineInput()
	if trigger == "setup.method" {
		w.Focus = "method"
		if choice == "configure" {
			m.openDownloads()
			return nil
		}
		m.selectDownloadMethod(choice)
		w.InstallRequested = false
		if !m.downloads.Changed() {
			m.downloads.Reset()
			if !w.Specific && w.UpdateCheck.LatestVersion == "" {
				return m.checkInstallVersion()
			}
			return nil
		}
		if m.downloads.Route().ValidateForSave() != nil {
			switch choice {
			case download.MethodAccelerated:
				return m.focusInlineAddress("prefix")
			case download.MethodProxy:
				return m.focusInlineAddress("proxy-url")
			}
		}
		return m.saveInlineRoute()
	}
	if choice == "local" {
		return m.beginInlineInstall(true, false)
	}
	var cmd tea.Cmd
	if w.LocalMode {
		w.Specific = choice == "specific"
		cmd = m.wizardActivate("local-mode")
	} else {
		cmd = m.wizardActivate("version-mode")
	}
	m.focus = trigger
	if w.Specific {
		m.focus, w.Focus = "setup.version-input", "version-input"
		w.Version.Focus()
	}
	m.revealContentFocus()
	return cmd
}

func (m *Model) installManagerLabel() string {
	return corestatus.ManagerLabel(m.locale, m.snapshot.Capabilities)
}

func (d *inlineInstallDocument) installOptions(o dashboardOptions, title string) {
	m := d.model
	w := &m.wizard
	state, _, color := headerCoreState(o)
	if !o.StateUnavailable && !o.Snapshot.Installed && o.CoreAction == "" {
		state = "○ " + m.tr("dashboard.status.notInstalled")
	}
	// Keep the card and shoreline fixed while resolving and preflighting.
	preparing := m.busy && (m.job == "resolve" || m.job == "prepare")
	if preparing && d.floating() {
		state, color = m.spinner.View()+" "+layout.Clean(m.message), theme.Muted
	}
	heading := theme.Render(lipgloss.NewStyle().Bold(true).Render(title), theme.PageTitleForeground, theme.Panel, o.Dim)
	status := theme.Render(state, color, theme.Panel, o.Dim)
	d.Lines = append(d.Lines, layout.Pair(heading, status, d.width))
	if reason := corestatus.InstallIssue(m.snapshot, m.locale); reason != "" {
		d.space()
		d.line(reason, theme.Warning)
		return
	}
	osName := runtime.GOOS
	if osName == "linux" {
		osName = "Linux"
	}
	platform := osName + " / " + release.RecommendedVariant() + " · " + m.installManagerLabel()
	if d.illustrated && ansi.StringWidth(platform) > d.width {
		platform = strings.Replace(platform, " / ", "/", 1)
	}
	if purpose := m.tr("dashboard.setup.purpose"); d.illustrated && ansi.StringWidth(platform+purpose)+3 <= d.width {
		platform = layout.Pair(platform, purpose, d.width)
	}
	d.line(platform, theme.Muted)
	if d.roomy || !d.illustrated {
		d.space()
	}
	d.line(strings.Repeat("─", d.width), theme.Divider)
	if err := m.snapshot.ReleaseDownloadDiagnostic; err != nil {
		d.line(m.localizeError(err), theme.Warning)
		d.space()
	}
	d.installFields(o)
	if !w.LocalMode && !w.Specific {
		failed := w.FailedKind == "install-check" && w.Problem != ""
		if failed {
			notice := inlineInstallDocument{model: m, width: d.width - 1}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+m.tr("dashboard.setup.versionCheckFailed"), theme.Warning)
			notice.space()
			notice.buttons(
				modal.Action{ID: "change-route", Label: m.tr("dashboard.setup.changeRoute")},
				modal.Action{ID: "choose-file", Label: m.tr("dashboard.setup.chooseFile")},
				modal.Action{ID: "resolve", Label: m.tr("wizard.retry")},
			)
			marker := layout.Block{Lines: make([]string, len(notice.Lines))}
			for i := range marker.Lines {
				marker.Lines[i] = theme.Render("▌", theme.Warning, theme.Panel, false)
			}
			d.space()
			d.Append(widget.Join(0, marker, notice.Block))
		} else if !m.busy && !m.downloads.Changed() && m.inlineVersionCtx == nil && w.UpdateCheck.LatestVersion == "" && w.Problem == "" {
			d.control("resolve", m.tr("wizard.version.check_again"))
		}
	}
	if preparing && !d.floating() {
		d.line(m.spinner.View()+" "+layout.Clean(m.message), theme.Muted)
	}
	if w.Problem != "" && w.FailedKind != "install-check" {
		d.line(layout.Clean(w.Problem), theme.Error)
		if w.FailedKind != "save-network" {
			var actions []modal.Action
			if !w.LocalMode {
				actions = append(actions, modal.Action{ID: "network", Label: m.tr("dashboard.setup.changeRoute")})
			}
			d.buttons(append(actions, modal.Action{ID: "resolve", Label: m.tr("wizard.retry")})...)
		}
	}
	if w.InstallCancelled {
		d.space()
		d.line(m.tr("dashboard.setup.installCancelled"), theme.Muted)
	}
}

func (d *inlineInstallDocument) installFields(o dashboardOptions) {
	m := d.model
	label := m.tr("wizard.download_install")
	if m.wizard.LocalMode {
		label = m.tr("dashboard.setup.installLocal")
	}
	action := inlineInstallDocument{model: m, width: d.width}
	action.buttons(modal.Action{ID: "install", Label: label})
	form := m.installSourceForm(d.width, true)
	form.Controls.Dim, form.Compact = o.Dim, d.illustrated
	d.Append(form.Render(action.Block))
}

func (m *Model) installSelect(id string) widget.Select {
	if id == "setup.method" {
		return m.downloads.Selector(m.locale, m.icons())
	}
	return m.wizard.SourceSelector(m.locale, m.icons())
}

func (m *Model) installSourceForm(width int, inline bool) core.SourceForm {
	f := core.SourceForm{
		Model: &m.wizard, Menu: &m.menu, Locale: m.locale, Width: width, Inline: inline,
		Checking:  m.inlineVersionCtx != nil || m.job == "check-update",
		LocalOnly: m.snapshot.ReleaseDownloadDiagnostic != nil,
		Controls: widget.ControlState{
			Icons: m.icons(), Hover: m.hover, Plain: m.lowColor(),
			Disabled: m.quitting || m.busy && (!inline || m.job != "check-update"),
		},
	}
	if m.wizard.LocalMode {
		f.FileLabelWidth = m.installLabelWidth("dashboard.setup.file")
	}
	if !inline {
		f.Controls.Focus, f.Controls.PointerFocus, f.Controls.Surface = m.wizard.Focus, m.dialogPointer, modalBackground
		f.MethodLabel = m.wizardSourceName(m.downloads.Saved)
		return f
	}
	f.Controls.Focus, f.Controls.PointerFocus, f.Controls.Surface = m.focus, m.pagePointer, theme.Panel
	if !m.wizard.LocalMode {
		f.Method = m.downloads.Selector(m.locale, m.icons())
		switch f.Method.Value {
		case download.MethodAccelerated:
			f.Address = &m.downloads.Prefix
		case download.MethodProxy:
			f.Address = &m.downloads.Proxy
		}
	}
	return f
}
