package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const (
	bypassFullHeight      = 30
	bypassField           = "bypass.common"
	terminalBypassField   = "bypass.terminal"
	systemBypassField     = "bypass.system"
	terminalBypassSection = "bypass.terminalSection"
	systemBypassSection   = "bypass.systemSection"
)

func (m *Model) bypassPreview(scope localproxy.BypassScope) app.BypassPreview {
	if scope == localproxy.SystemBypass {
		return m.snapshot.SystemProxy.Bypass
	}
	return m.snapshot.TerminalBypass
}

func (p *portsState) initBypass(r localproxy.BypassRules) {
	p.step, p.focus, p.bypassOriginal = "edit", bypassField, r
	p.access.sections = make(map[string]bool)
	area := func(list, example string) *textarea.Model {
		return newAccessTextarea(strings.ReplaceAll(list, ",", "\n"), example, 3)
	}
	p.access.areas = map[string]*textarea.Model{
		bypassField:         area(r.CommonBypass, "example.org"),
		terminalBypassField: area(r.TerminalBypass, "build.example.org"),
		systemBypassField:   area(r.SystemBypass, "intranet.example.org"),
	}
	for _, field := range p.access.areas {
		if field.Err != nil {
			p.step, p.focus = "load-error", "ports.cancel"
		}
	}
}

// Folded fields remain part of the draft and are validated before any write.
func (p *portsState) bypassValues() (localproxy.BypassRules, localproxy.BypassScope, error) {
	fields := p.access.areas
	return (localproxy.BypassRules{
		CommonBypass:   fields[bypassField].Value(),
		TerminalBypass: fields[terminalBypassField].Value(),
		SystemBypass:   fields[systemBypassField].Value(),
	}).Normalized()
}

func (m *Model) bypassDocument(d *wizardDocument) []wizardButton {
	p := &m.ports
	if p.step == "load-error" {
		d.line(m.tr("access.listTooLong"))
		return []wizardButton{{"ports.cancel", m.tr("profiles.close")}}
	}
	rules, invalid, err := p.bypassValues()
	d.disabled = func(id string) bool { return id == "ports.save" && (err != nil || rules == p.bypassOriginal) }
	field := func(scope localproxy.BypassScope, id string) {
		height := 3
		if m.height < bypassFullHeight {
			height = 2
		}
		if area := p.textarea(id); area.Height() != height {
			area.SetHeight(height)
		}
		m.accessTextarea(d, id, invalid == scope)
		if invalid == scope {
			d.line(theme.Render(m.localizeError(err), theme.Error, modalBackground, false))
			if p.focus == id {
				d.focusedRowEnd = len(d.lines)
			}
		}
	}
	d.label(m.tr(bypassField))
	d.hint(m.tr("bypass.help.common"))
	field(localproxy.CommonBypass, bypassField)
	m.bypassDefaults(d)
	d.space()
	specific := func(scope localproxy.BypassScope, section, id, value string) {
		summary := m.tr("bypass.none")
		if invalid == scope {
			summary = m.tr("bypass.invalid")
		} else if count := localproxy.BypassCount(value); count > 0 {
			summary = m.tr("bypass.count", count)
		}
		expanded := p.access.sections[section]
		m.disclosureRow(d, section, m.tr(section), summary, expanded)
		if expanded {
			d.hint(m.tr("bypass.help." + string(scope)))
			field(scope, id)
			m.bypassDetails(d, scope, rules.For(scope), err == nil)
			if p.focus == section || p.focus == id {
				d.focusedRowEnd = len(d.lines)
			}
		}
	}
	specific(localproxy.TerminalBypass, terminalBypassSection, terminalBypassField, rules.TerminalBypass)
	specific(localproxy.SystemBypass, systemBypassSection, systemBypassField, rules.SystemBypass)
	return []wizardButton{{"ports.cancel", m.tr("ports.cancel")}, {"ports.save", m.tr("profile_settings.save")}}
}

func (m *Model) bypassDefaults(d *wizardDocument) {
	label := m.tr("bypass.defaults")
	defaults := strings.ReplaceAll(localproxy.Bypass, ",", ", ")
	action := m.accessTextAction("bypass.lan", m.tr("bypass.lan"), theme.Accent, !m.busy)
	info := theme.Render(label, theme.Muted, modalBackground, false) + "  " + defaults
	gap := d.width - ansi.StringWidth(info) - ansi.StringWidth(action.Lines[0])
	if gap >= 2 {
		appendAccessFields(d, gap, layout.Block{Lines: []string{info}}, action)
		return
	}
	if ansi.StringWidth(action.Lines[0]) <= d.width {
		appendAccessFields(d, 0, action)
	} else {
		d.control("bypass.lan", m.tr("bypass.lan"), m.ports.focus)
	}
	d.space()
	d.networkValue(label, defaults)
}

func (m *Model) bypassDetails(d *wizardDocument, scope localproxy.BypassScope, value string, valid bool) {
	preview := m.bypassPreview(scope)
	available := scope != localproxy.SystemBypass || m.snapshot.Capabilities.SystemProxy.Supported
	row := func(label, value string) {
		if d.width < 48 || m.height < bypassFullHeight {
			d.networkValue(label, value)
			return
		}
		d.preferGap()
		d.accessReviewRow(label, value)
	}
	show := func(key, list string) {
		switch list {
		case "":
			list = m.tr("bypass.none")
		case localproxy.Bypass:
			if !preview.Hidden && !preview.Reversed {
				list = m.tr("bypass.defaultsOnly")
			}
		}
		label := m.tr(key)
		value := strings.ReplaceAll(list, ",", ", ")
		if key == "bypass.reversed" {
			// Keep the exception direction together above the destinations.
			d.preferGap()
			d.hint(label)
			d.line(layout.Clean(value))
			return
		}
		row(label, value)
	}
	if m.height >= bypassFullHeight {
		d.space()
	}
	if available && preview.Inherited != "" {
		show("bypass.inherited", preview.Inherited)
	}
	matches := false
	if valid {
		effective := preview.Effective(scope, value)
		show("bypass.effective", effective)
		// Partial observations and reverse exception lists cannot confirm a match.
		matches = !preview.Hidden && !preview.Reversed && preview.Current == effective
		if effective == "*" {
			d.line(theme.Render(m.tr("bypass.all"), theme.Warning, modalBackground, false))
		}
	}
	if available {
		key := "bypass.current." + string(scope)
		switch {
		case preview.Reversed:
			show("bypass.reversed", preview.Current)
		case matches:
			row(m.tr(key), m.tr("bypass.matches"))
		default:
			show(key, preview.Current)
		}
	} else {
		d.hint(m.tr("bypass.offline"))
	}
	if preview.Hidden {
		d.line(m.tr("bypass.hidden"))
	}
	if scope == localproxy.TerminalBypass && !matches {
		key := "bypass.terminalTiming"
		if shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell) {
			key = "bypass.manualTiming"
		}
		if m.height >= bypassFullHeight {
			d.space()
		}
		d.hint(m.tr(key))
	}
}

func (m *Model) bypassAction(id string) tea.Cmd {
	p := &m.ports
	if id == "bypass.refresh" && p.open && p.kind == "bypass" && p.step == "result" && !m.quitting {
		ctx := m.newJob("ports-bypass-refresh")
		jobID, backend, applied := m.id, m.backend, p.applied
		return tea.Batch(func() tea.Msg {
			// A user-requested retry remains cancellable and never repeats the write.
			read, cancel := context.WithTimeout(ctx, stateRefreshTimeout)
			defer cancel()
			snapshot, err := backend.Snapshot(read)
			return portsMsg{id: jobID, kind: "bypass-refresh", saveOutcome: observedSave(applied, snapshot, err)}
		}, m.spinner.Tick)
	}
	if !p.open || p.kind != "bypass" || p.step != "edit" {
		return nil
	}
	if area := p.textarea(id); area != nil {
		p.focus, p.reveal = id, true
		return area.Focus()
	}
	switch id {
	case terminalBypassSection, systemBypassSection:
		p.access.sections[id] = !p.access.sections[id]
		p.focus, p.reveal = id, true
	case "bypass.lan":
		field := p.textarea(bypassField)
		// Preserve the draft, including invalid text that still needs correction.
		existing := strings.Split(localproxy.MergeBypass(field.Value()), ",")
		var missing []string
		for _, prefix := range strings.Split(localproxy.PrivateNetworks, ",") {
			if !slices.Contains(existing, prefix) {
				missing = append(missing, prefix)
			}
		}
		if len(missing) > 0 {
			lines := strings.TrimSpace(field.Value())
			if lines != "" {
				lines += "\n"
			}
			field.SetValue(lines + strings.Join(missing, "\n"))
			p.err = ""
		}
	}
	return nil
}

func (m *Model) saveBypass() tea.Cmd {
	p := &m.ports
	if p.step != "edit" {
		return nil
	}
	value, invalid, err := p.bypassValues()
	if err != nil {
		p.focus, p.reveal = bypassField, true
		switch invalid {
		case localproxy.TerminalBypass:
			p.focus, p.access.sections[terminalBypassSection] = terminalBypassField, true
		case localproxy.SystemBypass:
			p.focus, p.access.sections[systemBypassSection] = systemBypassField, true
		}
		return nil
	}
	original, backend := p.bypassOriginal, m.backend
	if value == original {
		return nil
	}
	p.desktopBypassChanged = value.For(localproxy.SystemBypass) != original.For(localproxy.SystemBypass)
	ctx := m.newJob("ports-bypass")
	jobID := m.id
	return tea.Batch(func() tea.Msg {
		err := backend.SaveBypassRules(ctx, original, value)
		// Shell and desktop synchronization runs after the preference commit.
		issue, ok := errors.AsType[*diagnostic.Error](err)
		committed := err == nil || ok && issue.Code == "bypass.sync"
		return portsMsg{id: jobID, kind: "bypass", savedBypass: value, err: err,
			saveOutcome: observeSave(ctx, backend, committed)}
	}, m.spinner.Tick)
}

func (m *Model) acceptBypass(msg portsMsg) {
	p := &m.ports
	p.applied = msg.committed
	if msg.kind == "bypass" {
		if p.applied {
			p.bypassOriginal = msg.savedBypass
		}
		p.err = m.localizeError(msg.err)
		if !p.applied {
			p.err = m.tr("bypass.writeFailed", p.err)
		}
	}
	p.refreshError = ""
	if msg.snapshot == nil {
		p.refreshError = m.tr("bypass.refreshFailed", m.localizeError(msg.refreshError))
	} else if !p.applied {
		p.step, p.focus = "edit", bypassField
		return
	} else if msg.snapshot.BypassRules != p.bypassOriginal {
		p.refreshError = m.tr("bypass.stale")
	} else if desktop := msg.snapshot.SystemProxy; msg.err == nil && (!p.desktopBypassChanged || desktop.State != "error" && (desktop.State != "on" || desktop.BypassApplied())) {
		p.err = ""
		m.message = m.bypassStatus()
		m.closePorts()
		return
	}
	p.step, p.focus = "result", "ports.cancel"
	p.viewport.GotoTop()
}

func (m *Model) bypassStatus() string {
	if !m.ports.desktopBypassChanged || m.snapshotStale || m.ports.refreshError != "" {
		return m.tr("bypass.saved")
	}
	if m.snapshot.SystemProxy.BypassApplied() {
		return m.tr("bypass.confirmed")
	}
	return m.tr("bypass.pending")
}

func (m *Model) bypassResult(d *wizardDocument) []wizardButton {
	p := &m.ports
	if p.applied {
		d.line(m.bypassStatus())
	}
	if p.refreshError != "" {
		d.line(theme.Render(p.refreshError, theme.Warning, modalBackground, false))
	} else if p.desktopBypassChanged && m.snapshot.Capabilities.SystemProxy.Supported {
		m.systemProxyReadback(d)
	}
	return []wizardButton{{"ports.cancel", m.tr("profiles.close")}, {"bypass.refresh", m.tr("bypass.refresh")}}
}
