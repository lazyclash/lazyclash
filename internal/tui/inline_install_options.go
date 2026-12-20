package tui

import (
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/corestatus"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func (m *Model) installSelect(id string) components.Select {
	w := &m.wizard
	if id == "setup.method" {
		items := make([]components.MenuItem, 0, 5)
		for _, method := range m.downloadMethods() {
			items = append(items, components.MenuItem{ID: method, Label: m.tr("wizard.method." + method)})
		}
		items = append(items, components.MenuItem{ID: "configure", Command: true, Label: m.tr("dashboard.setup.configureMethod")})
		return components.Select{Icons: m.icons(), Value: m.inlineDownloadRoute().Method, Items: items, Layout: components.SelectField}
	}
	value := "stable"
	if w.localMode {
		value = "local"
	} else if w.specific {
		value = "specific"
	}
	stable := m.tr("dashboard.setup.stable")
	if w.updateCheck.LatestVersion != "" {
		stable = m.tr("dashboard.setup.stableRelease", layout.Clean(w.updateCheck.LatestVersion))
	}
	return components.Select{Icons: m.icons(), Value: value, Layout: components.SelectField, Items: []components.MenuItem{
		{ID: "stable", Label: stable},
		{ID: "specific", Label: m.tr("dashboard.setup.pinned")},
		{ID: "local", Label: m.tr("dashboard.setup.file")},
	}}
}

func (m *Model) applyInstallChoice(trigger, choice string) tea.Cmd {
	w := &m.wizard
	if !w.inline || w.step != stepVersion || !m.pageSelectionMenuAvailable("overview") || choice == "" {
		return nil
	}
	control := m.installSelect(trigger)
	if control.Value == choice {
		return nil
	}
	m.blurInlineInput()
	if trigger == "setup.method" {
		w.focus = "method"
		if choice == "configure" {
			m.openNetwork()
			return nil
		}
		m.selectDownloadMethod(choice)
		w.installRequested = false
		if !m.inlineRouteChanged() {
			w.resetDownloadDraft()
			if !w.specific && w.updateCheck.LatestVersion == "" {
				return m.checkInstallVersion()
			}
			return nil
		}
		if m.inlineDownloadRoute().ValidateForSave() != nil {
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
	if w.localMode {
		w.specific = choice == "specific"
		cmd = m.wizardActivate("local-mode")
	} else {
		cmd = m.wizardActivate("version-mode")
	}
	m.focus = trigger
	if w.specific {
		m.focus, w.focus = "setup.version-input", "version-input"
		w.version.Focus()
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
	if !w.localMode && !w.specific {
		failed := w.failedKind == "install-check" && w.err != ""
		if failed {
			notice := inlineInstallDocument{model: m, width: d.width - 1}
			// Start the message at the first button face, after its focus gutter.
			notice.line(" "+m.tr("dashboard.setup.versionCheckFailed"), theme.Warning)
			notice.space()
			notice.buttons(
				wizardButton{"change-route", m.tr("dashboard.setup.changeRoute")},
				wizardButton{"choose-file", m.tr("dashboard.setup.chooseFile")},
				wizardButton{"resolve", m.tr("wizard.retry")},
			)
			marker := layout.Block{Lines: make([]string, len(notice.Lines))}
			for i := range marker.Lines {
				marker.Lines[i] = theme.Render("▌", theme.Warning, theme.Panel, false)
			}
			d.space()
			d.Append(components.Join(0, marker, notice.Block))
		} else if !m.busy && !m.inlineRouteChanged() && m.inlineVersionCtx == nil && w.updateCheck.LatestVersion == "" && w.err == "" {
			d.control("resolve", m.tr("wizard.version.check_again"))
		}
	}
	if preparing && !d.floating() {
		d.line(m.spinner.View()+" "+layout.Clean(m.message), theme.Muted)
	}
	if w.err != "" && w.failedKind != "install-check" {
		d.line(layout.Clean(w.err), theme.Error)
		if w.failedKind != "save-network" {
			var actions []wizardButton
			if !w.localMode {
				actions = append(actions, wizardButton{"network", m.tr("dashboard.setup.changeRoute")})
			}
			d.buttons(append(actions, wizardButton{"resolve", m.tr("wizard.retry")})...)
		}
	}
	if w.installCancelled {
		d.space()
		d.line(m.tr("dashboard.setup.installCancelled"), theme.Muted)
	}
}

func (d *inlineInstallDocument) installFields(o dashboardOptions) {
	m := d.model
	label := m.tr("wizard.download_install")
	if m.wizard.localMode {
		label = m.tr("dashboard.setup.installLocal")
	}
	action := inlineInstallDocument{model: m, width: d.width}
	action.buttons(wizardButton{"install", label})
	form := installSourceForm{model: m, width: d.width, inline: true, dim: o.Dim, compact: d.illustrated}
	d.Append(form.render(action.Block))
}
