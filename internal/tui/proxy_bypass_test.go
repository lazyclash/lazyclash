package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/localproxy"
)

func TestTerminalSettingsEditBypassInlineAndSaveDefaultTogether(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {90, 31}} {
		b := hostTUNBackend()
		b.snapshot.TerminalBypass = app.BypassPreview{Inherited: "work.test", Current: "work.test", Custom: "old.test"}
		m := terminalConfigModel(t, b)
		m.width, m.height = size[0], size[1]
		m.locale = i18n.New(i18n.Chinese)
		m.layout()
		doc, _, _ := m.portsDocument(28)
		if slices.Contains(m.ports.controls, bypassField) || !strings.Contains(ansi.Strip(strings.Join(doc.lines, "\n")), m.tr("bypass.counts", 3, 1)) {
			t.Fatal("collapsed list omitted saved counts or exposed its editor")
		}
		m.portsActivate("terminal.default")
		m.openTerminalPorts()
		m.ports.mixed.SetValue("12345")
		m.preparePorts()
		m.portsActivate(bypassSection)
		m.layout()
		area := m.ports.textarea(bypassField)
		if m.ports.kind != "terminal" || !slices.Contains(m.ports.controls, "terminal.ports") || area.Value() != "old.test" {
			t.Fatal("opening the list left terminal settings")
		}
		area.SetValue("https://user:secret@example.org")
		m.portsActivate(bypassSection)
		m.layout()
		if hasAction(m.targets, "ports.save") || m.preparePorts() != nil || m.ports.focus != bypassField || !m.ports.terminal.bypass.expanded {
			t.Fatal("invalid collapsed list could be saved or its error was unreachable")
		}
		area.SetValue("Corp.test,\ncorp.test")
		m.portsActivate("bypass.lan")
		m.portsActivate("bypass.lan")
		m.layout()
		if strings.Count(area.Value(), "10.0.0.0/8") != 1 || b.snapshot.TerminalBypass.Custom != "old.test" {
			t.Fatal("preset duplicated entries or saved the draft")
		}
		expected := []string{bypassSection, bypassField, "bypass.lan", "ports.cancel", "ports.save"}
		start := slices.Index(m.ports.controls, bypassSection)
		if start < 0 || !slices.Equal(m.ports.controls[start:], expected) {
			t.Fatalf("wrong action order %v", m.ports.controls)
		}
		m.ports.focus = "bypass.lan"
		m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		if m.ports.focus != bypassField {
			t.Fatal("reverse Tab missed the list")
		}
		m.portsActivate(bypassSection)
		m.portsActivate(bypassSection)
		doc, _, _ = m.portsDocument(100)
		text := ansi.Strip(strings.Join(doc.lines, "\n"))
		for _, want := range []string{m.tr("bypass.counts", 3, 4), "work.test, localhost, 127.0.0.1, ::1, corp.test", "192.168.0.0/16"} {
			if !strings.Contains(text, want) {
				t.Fatalf("preview lost %q after collapse", want)
			}
		}
		m.portsActivate(bypassSection)
		m = finishDirectSave(t, m, m.portsActivate("ports.save"))
		if m.ports.result.Settings.MixedPort != 12345 || !b.snapshot.TerminalDefault || b.snapshot.TerminalBypass.Custom != "corp.test,"+localproxy.PrivateNetworks {
			t.Fatal("save did not commit the entire terminal draft")
		}
		m.stopRuntime()
	}
}

func TestCancelTerminalSettingsDiscardsDefaultAndBypass(t *testing.T) {
	b := hostTUNBackend()
	m := terminalConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate("terminal.default")
	m.openTerminalPorts()
	m.ports.mixed.SetValue("12345")
	m.preparePorts()
	m.portsActivate(bypassSection)
	m.portsActivate("bypass.lan")
	m.portsActivate(bypassSection)
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = update(m, actionCmd(t, m.activate("network.terminalDetails"))())
	if m.ports.terminal.mixedPort != 7897 || m.ports.terminal.bypass.expanded || m.ports.textarea(bypassField).Value() != "" || m.ports.terminal.defaultEnabled {
		t.Fatal("cancel retained edits or expanded state")
	}
}

func TestSystemSettingsEditBypassIndependentlyWithAndWithoutDesktop(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		b := &systemProxyBackend{fakeBackend: hostTUNBackend()}
		b.snapshot.TerminalBypass.Custom = "terminal.test"
		b.snapshot.Capabilities.SystemProxy.Supported = desktop
		b.snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true, Bypass: app.BypassPreview{Current: "observed.test", Inherited: "observed.test"}}
		m := ready(b.fakeBackend)
		m.backend, m.width, m.height, m.page, m.focus = b, 110, 40, "settings", "network.systemDetails"
		m.activate(m.focus)
		m.layout()
		if m.ports.kind != "system" || slices.Contains(m.ports.controls, bypassField) {
			t.Fatal("system settings did not open with a collapsed list")
		}
		m.portsActivate(bypassSection)
		m.layout()
		m.portsActivate(bypassField)
		m, _ = update(m, tea.PasteMsg{Content: "desktop.test"})
		doc, _, _ := m.portsDocument(100)
		body := ansi.Strip(strings.Join(doc.lines, "\n"))
		if !strings.Contains(body, "desktop.test") || strings.Contains(body, m.tr("bypass.current.system")) != desktop || strings.Contains(body, m.tr("bypass.offline")) == desktop {
			t.Fatal("incorrect desktop preview or headless readback")
		}
		if m.portsActivate("system.enable") != nil || !m.ports.open {
			t.Fatal("desktop action discarded the draft")
		}
		m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
		if m.ports.open || m.focus != "network.systemDetails" || len(b.requests) != 0 || b.snapshot.SystemProxy.Bypass.Custom != "desktop.test" || b.snapshot.TerminalBypass.Custom != "terminal.test" {
			t.Fatal("system save changed the terminal, enabled desktop or lost the settings entry")
		}
		m.stopRuntime()
	}
}

type bypassSaveBackend struct {
	*fakeBackend
	writeErr, syncErr error
	writes            int
}

func (b *bypassSaveBackend) SaveSystemProxyBypass(ctx context.Context, original, custom string) error {
	b.writes++
	if b.writeErr != nil {
		return b.writeErr
	}
	if err := b.fakeBackend.SaveSystemProxyBypass(ctx, original, custom); err != nil {
		return err
	}
	if b.syncErr != nil {
		return diagnostic.New("bypass.sync", "List saved. Synchronization failed: %w", b.syncErr)
	}
	return nil
}

func bypassSaveModel(t *testing.T) (Model, *bypassSaveBackend) {
	t.Helper()
	b := &bypassSaveBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true, Bypass: app.BypassPreview{Custom: "old.test"}}
	m := ready(b.fakeBackend)
	m.backend, m.width, m.height, m.page, m.focus = b, 40, 16, "settings", "network.systemDetails"
	m.activate(m.focus)
	m.portsActivate(bypassSection)
	m.ports.desktop.entries.SetValue("NEW.test, new.test")
	m.layout()
	return m, b
}

func TestSystemBypassWriteFailurePreservesDraft(t *testing.T) {
	for _, readFailure := range []bool{false, true} {
		m, b := bypassSaveModel(t)
		b.writeErr = errors.New("disk full")
		if readFailure {
			b.snapshotErr = errors.New("read failed")
		}
		m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
		if readFailure {
			if m.ports.applied || m.ports.refreshError == "" || !m.snapshotStale || !strings.Contains(m.ports.err, "disk full") {
				t.Fatalf("read failure obscured the failed write: %s, %s", m.ports.err, m.ports.refreshError)
			}
			b.snapshotErr = nil
			m, _ = update(m, actionCmd(t, m.portsActivate("bypass.refresh"))())
		}
		if m.ports.step != "edit" || m.ports.applied || m.ports.desktop.original != "old.test" ||
			m.ports.desktop.entries.Value() != "NEW.test, new.test" || m.ports.err != m.tr("bypass.writeFailed", "disk full") || b.writes != 1 {
			t.Fatal("failed write lost the original list, draft, or actionable error")
		}
		b.writeErr = nil
		m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
		if m.ports.open || b.writes != 2 || b.snapshot.SystemProxy.Bypass.Custom != "new.test" || m.message != m.tr("bypass.pending") {
			t.Fatalf("retry did not save the corrected draft: %q", m.message)
		}
		m.stopRuntime()
	}
}

func TestSystemBypassSavedWithIncompleteStatus(t *testing.T) {
	for _, tc := range []struct {
		name             string
		syncErr, readErr bool
	}{
		{"sync", true, false}, {"read", false, true}, {"both", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := bypassSaveModel(t)
			defer m.stopRuntime()
			if tc.syncErr {
				b.syncErr = errors.New("desktop refused")
			}
			if tc.readErr {
				b.snapshotErr = errors.New("read failed")
			}
			m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
			if !m.ports.open || m.ports.step != "result" || !m.ports.applied || m.ports.desktop.original != "new.test" || m.ports.desktop.changed() ||
				m.snapshotStale != tc.readErr || strings.Contains(m.ports.err, "desktop refused") != tc.syncErr || strings.Contains(m.ports.refreshError, "read failed") != tc.readErr {
				t.Fatalf("incorrect save outcome: %s, %s, %s", m.ports.step, m.ports.err, m.ports.refreshError)
			}
			doc, _, _ := m.portsDocument(80)
			body := ansi.Strip(strings.Join(doc.lines, "\n"))
			status := "bypass.pending"
			if tc.readErr {
				status = "bypass.saved"
			}
			if !strings.Contains(body, m.tr(status)) || m.ports.focus != "ports.cancel" || !slices.Equal(m.ports.controls, []string{"ports.cancel", "bypass.refresh"}) ||
				m.portsActivate("system.enable") != nil || m.portsActivate("ports.save") != nil || m.portsActivate("ports.retry") != nil || m.ports.step != "result" {
				t.Fatalf("unexpected result actions or status: %v %q", m.ports.controls, body)
			}
			m, _ = update(m, special(tea.KeyTab))
			if m.ports.focus != "bypass.refresh" {
				t.Fatal("refresh was not reachable by Tab")
			}
			var cmd tea.Cmd
			m, cmd = update(m, special(tea.KeyEnter))
			m, _ = update(m, actionCmd(t, cmd)())
			if tc.readErr {
				if !m.ports.open || !m.snapshotStale || b.writes != 1 || m.ports.desktop.original != "new.test" {
					t.Fatal("a second read failure lost the saved state")
				}
				b.snapshotErr = nil
				b.snapshot.SystemProxy.State = "on"
				b.snapshot.SystemProxy.Bypass.Current = localproxy.MergeBypass(localproxy.Bypass, "new.test")
				m, cmd = click(m, findTarget(t, m, "bypass.refresh"))
				m, _ = update(m, actionCmd(t, cmd)())
			}
			want := "bypass.pending"
			if tc.readErr {
				want = "bypass.confirmed"
			}
			if m.ports.open || m.snapshotStale || m.ports.err != "" || m.snapshot.SystemProxy.Bypass.Custom != "new.test" || b.writes != 1 || m.message != m.tr(want) {
				t.Fatalf("refresh did not recover without repeating the save: %d writes, message %q", b.writes, m.message)
			}
		})
	}
}

func TestSystemBypassRefreshKeepsSavedBaselineWhenPreferencesChange(t *testing.T) {
	m, b := bypassSaveModel(t)
	defer m.stopRuntime()
	m.locale = i18n.New(i18n.Chinese)
	b.snapshot.SystemProxy.State = "on"
	b.snapshot.SystemProxy.Bypass.Current = localproxy.MergeBypass(localproxy.Bypass, "old.test")
	m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
	if !m.ports.open || m.systemBypassStatus() != m.tr("bypass.pending") || !m.targetVisible("bypass.refresh") {
		t.Fatal("old desktop list was reported as applied or could not be refreshed")
	}
	b.snapshot.SystemProxy.Bypass.Custom = "external.test"
	b.snapshot.SystemProxy.Bypass.Current = localproxy.MergeBypass(localproxy.Bypass, "external.test")
	m, _ = update(m, actionCmd(t, m.portsActivate("bypass.refresh"))())
	if !m.ports.open || m.ports.desktop.original != "new.test" || m.ports.refreshError != m.tr("bypass.stale") ||
		m.systemBypassStatus() != m.tr("bypass.saved") || b.writes != 1 {
		t.Fatal("an external change was mistaken for confirmation of the saved list")
	}
	m.portsActivate("ports.cancel")
	m.openNetworkConfig("system")
	if m.ports.desktop.original != "external.test" || m.ports.desktop.changed() {
		t.Fatal("reopening the editor did not use the latest external preference")
	}
}
