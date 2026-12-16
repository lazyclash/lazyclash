package tui

import (
	"context"
	"errors"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/shellintegration"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

const bypassField = "bypass.entries"
const bypassSection = "bypass.open"

func (m *Model) bypassPreview(scope localproxy.BypassScope) app.BypassPreview {
	if scope == localproxy.SystemBypass {
		return m.snapshot.SystemProxy.Bypass
	}
	return m.snapshot.TerminalBypass
}

// Each editor owns its text, baseline and disclosure state. Access rules
// and proxy authentication have separate textareas, not bypass drafts.
type bypassDraft struct {
	scope    localproxy.BypassScope
	original string
	entries  *textarea.Model
	expanded bool
}

func newBypassDraft(scope localproxy.BypassScope, original string) bypassDraft {
	return bypassDraft{
		scope: scope, original: original,
		entries: newAccessTextarea(strings.ReplaceAll(original, ",", "\n"), "example.org", 3),
	}
}

func (p *portsState) bypass() *bypassDraft {
	switch p.kind {
	case "terminal":
		return &p.terminal.bypass
	case "system":
		return &p.desktop
	}
	return nil
}

func (b *bypassDraft) value() (string, error) {
	if b.entries == nil {
		return b.original, nil
	}
	return localproxy.NormalizeBypass(b.scope, b.entries.Value())
}

func (b *bypassDraft) changed() bool {
	value, err := b.value()
	return err != nil || value != b.original
}

func (m *Model) bypassFields(d *wizardDocument) {
	p := &m.ports
	draft := p.bypass()
	scope := draft.scope
	preview := m.bypassPreview(scope)
	value, err := draft.value()
	customCount := 0
	if value != "" {
		customCount = 1 + strings.Count(value, ",")
	}
	summary := m.tr("bypass.counts", 1+strings.Count(localproxy.Bypass, ","), customCount)
	if err != nil {
		summary = m.tr("bypass.invalid")
	}
	m.disclosureRow(d, bypassSection, m.tr("bypass.list"), summary, draft.expanded)
	if !draft.expanded {
		return
	}
	d.label(m.tr("bypass.custom"))
	m.accessTextarea(d, bypassField, err != nil)
	d.line(m.tr("bypass.help." + string(scope)))
	if err != nil {
		d.line(theme.Render(m.localizeError(err), theme.Error, modalBackground, false))
	}
	d.control("bypass.lan", m.tr("bypass.lan"), p.focus)
	show := func(key, list string) {
		if list == "" {
			list = m.tr("bypass.none")
		}
		d.pair(m.tr(key), strings.ReplaceAll(list, ",", ", "))
	}
	d.space()
	show("bypass.defaults", localproxy.Bypass)
	desktopAvailable := scope != localproxy.SystemBypass || m.snapshot.Capabilities.SystemProxy.Supported
	if desktopAvailable {
		show("bypass.inherited", preview.Inherited)
	}
	if err == nil {
		show("bypass.effective", preview.Effective(scope, value))
		if slices.Contains(strings.Split(value, ","), "*") {
			d.line(m.tr("bypass.all"))
		}
	}
	if desktopAvailable {
		key := "bypass.current." + string(scope)
		if preview.Reversed {
			key = "bypass.reversed"
		}
		show(key, preview.Current)
	}
	if preview.Hidden {
		d.line(m.tr("bypass.hidden"))
	}
	if scope == localproxy.TerminalBypass {
		key := "bypass.terminalTiming"
		if shellintegration.ManualShell(m.snapshot.TerminalProxy.Shell) {
			key = "bypass.manualTiming"
		}
		d.line(m.tr(key))
	}
}

func (m *Model) bypassAction(id string) tea.Cmd {
	p := &m.ports
	if id == "bypass.refresh" && p.open && p.kind == "system" && p.step == "result" && !m.quitting {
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
	draft := p.bypass()
	if !p.open || draft == nil || draft.entries == nil || p.step != "edit" {
		return nil
	}
	if id == bypassSection {
		draft.expanded = !draft.expanded
		p.focus, p.reveal = id, true
		return nil
	}
	if !draft.expanded {
		return nil
	}
	field := draft.entries
	switch id {
	case bypassField:
		p.focus, p.reveal = id, true
		return field.Focus()
	case "bypass.lan":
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

func (m *Model) saveSystemBypass(value string) tea.Cmd {
	original, backend := m.ports.desktop.original, m.backend
	ctx := m.newJob("ports-bypass")
	jobID := m.id
	return tea.Batch(func() tea.Msg {
		err := backend.SaveSystemProxyBypass(ctx, original, value)
		// Desktop sync runs after the preference commit.
		issue, ok := errors.AsType[*diagnostic.Error](err)
		committed := err == nil || ok && issue.Code == "bypass.sync"
		return portsMsg{id: jobID, kind: "bypass", savedBypass: value, err: err,
			saveOutcome: observeSave(ctx, backend, committed)}
	}, m.spinner.Tick)
}

func (m *Model) acceptSystemBypass(msg portsMsg) {
	p := &m.ports
	p.applied = msg.committed
	if msg.kind == "bypass" {
		if p.applied {
			p.desktop.original = msg.savedBypass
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
		p.step, p.focus = "edit", bypassSection
		return
	} else if desktop := msg.snapshot.SystemProxy; desktop.Bypass.Custom != p.desktop.original {
		p.refreshError = m.tr("bypass.stale")
	} else if msg.err == nil && desktop.State != "error" && (desktop.State != "on" || desktop.BypassApplied()) {
		p.err = ""
		m.message = m.systemBypassStatus()
		m.closePorts()
		return
	}
	p.step, p.focus = "result", "ports.cancel"
	p.viewport.GotoTop()
}

func (m *Model) systemBypassStatus() string {
	if m.snapshotStale || m.ports.refreshError != "" {
		return m.tr("bypass.saved")
	}
	if m.snapshot.SystemProxy.BypassApplied() {
		return m.tr("bypass.confirmed")
	}
	return m.tr("bypass.pending")
}

func (m *Model) systemBypassResult(d *wizardDocument) []wizardButton {
	p := &m.ports
	if p.applied {
		d.line(m.systemBypassStatus())
	}
	if p.refreshError != "" {
		d.line(theme.Render(p.refreshError, theme.Warning, modalBackground, false))
	} else if m.snapshot.Capabilities.SystemProxy.Supported {
		m.systemProxyReadback(d)
	}
	return []wizardButton{{"ports.cancel", m.tr("profiles.close")}, {"bypass.refresh", m.tr("bypass.refresh")}}
}
