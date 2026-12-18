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

func bypassConfigModel(t *testing.T, b *fakeBackend) Model {
	t.Helper()
	m := ready(b)
	m.page, m.focus = "settings", "network.bypassDetails"
	m.activate(m.focus)
	m.layout()
	if !m.ports.open || m.ports.kind != "bypass" || m.ports.focus != bypassField {
		t.Fatal("shared rules did not open for editing")
	}
	return m
}

func TestBypassSectionSummaries(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		m := bypassConfigModel(t, hostTUNBackend())
		m.locale = i18n.New(lang)
		m.ports.textarea(bypassField).SetValue("shared.test")
		check := func(id, want string) {
			t.Helper()
			doc, _, _ := m.portsDocument(68)
			for _, hit := range doc.targets {
				if hit.ID == id {
					if line := ansi.Strip(doc.lines[hit.Y]); !strings.Contains(line, want) {
						t.Fatalf("%s: expected %q in %q", id, want, line)
					}
					return
				}
			}
			t.Fatalf("missing %s", id)
		}
		for section, field := range map[string]string{terminalBypassSection: terminalBypassField, systemBypassSection: systemBypassField} {
			check(section, m.tr("bypass.none"))
			m.portsActivate(section)
			check(section, m.tr("bypass.none"))
			m.ports.textarea(field).SetValue("one.test\ntwo.test")
			check(section, m.tr("bypass.count", 2))
			m.ports.textarea(field).SetValue("https://invalid.test")
			check(section, m.tr("bypass.invalid"))
			m.ports.textarea(field).SetValue("")
			m.portsActivate(section)
			check(section, m.tr("bypass.none"))
		}
		m.stopRuntime()
	}
}

func TestBypassRulesFoldedDraftAndSave(t *testing.T) {
	for _, size := range [][2]int{{40, 16}, {80, 24}, {120, 32}} {
		b := hostTUNBackend()
		b.snapshot.Capabilities.SystemProxy.Supported = false
		b.snapshot.BypassRules.TerminalBypass = "old.test"
		m := bypassConfigModel(t, b)
		m.locale = i18n.New(i18n.Chinese)
		m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		if m.ctrlCHasDraft() || hasAction(m.targets, "ports.save") || m.ports.textarea(terminalBypassField) != nil || m.ports.textarea(systemBypassField) != nil ||
			!slices.Contains(m.ports.controls, terminalBypassSection) || !slices.Contains(m.ports.controls, systemBypassSection) {
			t.Fatalf("wrong initial controls %v", m.ports.controls)
		}
		m, _ = update(m, tea.PasteMsg{Content: "*.Corp.test, shared.test"})
		m, _ = update(m, special(tea.KeyTab))
		if m.ports.focus != "bypass.lan" {
			t.Fatal(m.ports.focus)
		}
		m, _ = update(m, special(tea.KeyEnter))
		m.portsActivate("bypass.lan")
		if strings.Count(m.ports.textarea(bypassField).Value(), "10.0.0.0/8") != 1 {
			t.Fatal("LAN additions were not idempotent")
		}
		m.portsActivate(terminalBypassSection)
		m.ports.textarea(terminalBypassField).SetValue("https://bad")
		m.portsActivate(terminalBypassSection)
		m.layout()
		if hasAction(m.targets, "ports.save") || m.preparePorts() != nil || m.ports.focus != terminalBypassField || m.ports.textarea(terminalBypassField) == nil {
			t.Fatal("folded validation failed")
		}
		m.ports.textarea(terminalBypassField).SetValue("build.test")
		m.portsActivate(systemBypassSection)
		m.ports.textarea(systemBypassField).SetValue("office.test")
		m.portsActivate(terminalBypassSection)
		if m.ports.textarea(systemBypassField) == nil || !m.ctrlCHasDraft() {
			t.Fatal("sections are not independent")
		}
		m.portsActivate(systemBypassSection)
		m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
		shared := "shared.test," + localproxy.PrivateNetworks
		if m.ports.open || m.focus != "network.bypassDetails" || b.snapshot.TerminalBypass.Custom != ".corp.test,"+shared+",build.test" || b.snapshot.SystemProxy.Bypass.Custom != "*.corp.test,"+shared+",office.test" {
			t.Fatalf("incorrect merged lists %+v %v", b.snapshot.BypassRules, m.ports.open)
		}
		m.activate(m.focus)
		if m.ports.textarea(terminalBypassField) != nil || m.ports.textarea(systemBypassField) != nil || m.ctrlCHasDraft() {
			t.Fatal("reopen failed")
		}
		m.ports.textarea(bypassField).SetValue("discard.test")
		m, _ = update(m, special(tea.KeyEscape))
		if m.ports.open || b.snapshot.BypassRules.CommonBypass != "*.corp.test,"+shared {
			t.Fatal("cancelled rules saved")
		}
		m.stopRuntime()
	}
}

func TestTerminalOnlyRulesDoNotRequireDesktopReadback(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy.State = "error"
	m := bypassConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate(terminalBypassSection)
	m.ports.textarea(terminalBypassField).SetValue("*")
	m.portsActivate(terminalBypassSection)
	m, _ = update(m, actionCmd(t, m.portsActivate("ports.save"))())
	if m.ports.open || m.message != m.tr("bypass.saved") || b.snapshot.TerminalBypass.Custom != "*" || b.snapshot.SystemProxy.Bypass.Custom != "" {
		t.Fatal("terminal-only save depended on the desktop or changed desktop rules")
	}
}

type bypassSaveBackend struct {
	*fakeBackend
	writeErr, syncErr error
	writes            int
}

func (b *bypassSaveBackend) SaveBypassRules(ctx context.Context, original, custom localproxy.BypassRules) error {
	b.writes++
	if b.writeErr != nil {
		return b.writeErr
	}
	if err := b.fakeBackend.SaveBypassRules(ctx, original, custom); err != nil {
		return err
	}
	if b.syncErr != nil {
		return diagnostic.New("bypass.sync", "Rules saved. Synchronization failed: %w", b.syncErr)
	}
	return nil
}

func bypassSaveModel(t *testing.T) (Model, *bypassSaveBackend) {
	t.Helper()
	b := &bypassSaveBackend{fakeBackend: hostTUNBackend()}
	b.snapshot.BypassRules.SystemBypass = "old.test"
	b.snapshot.Capabilities.SystemProxy.Supported = true
	b.snapshot.SystemProxy = app.SystemProxyStatus{State: "off", CanEnable: true, Bypass: app.BypassPreview{Custom: "old.test"}}
	m := ready(b.fakeBackend)
	m.backend, m.width, m.height, m.page, m.focus = b, 40, 16, "settings", "network.bypassDetails"
	m.activate(m.focus)
	m.portsActivate(systemBypassSection)
	m.ports.access.areas[systemBypassField].SetValue("NEW.test, new.test")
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
		if m.ports.step != "edit" || m.ports.applied || m.ports.bypassOriginal.SystemBypass != "old.test" ||
			m.ports.access.areas[systemBypassField].Value() != "NEW.test, new.test" || m.ports.err != m.tr("bypass.writeFailed", "disk full") || b.writes != 1 {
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
			if !m.ports.open || m.ports.step != "result" || !m.ports.applied || m.ports.bypassOriginal.SystemBypass != "new.test" || m.ctrlCPortsDraft(&m.ports) ||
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
				if !m.ports.open || !m.snapshotStale || b.writes != 1 || m.ports.bypassOriginal.SystemBypass != "new.test" {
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
	if !m.ports.open || m.bypassStatus() != m.tr("bypass.pending") || !m.targetVisible("bypass.refresh") {
		t.Fatal("old desktop list was reported as applied or could not be refreshed")
	}
	b.snapshot.BypassRules.SystemBypass = "external.test"
	b.snapshot.SystemProxy.Bypass.Custom = "external.test"
	b.snapshot.SystemProxy.Bypass.Current = localproxy.MergeBypass(localproxy.Bypass, "external.test")
	m, _ = update(m, actionCmd(t, m.portsActivate("bypass.refresh"))())
	if !m.ports.open || m.ports.bypassOriginal.SystemBypass != "new.test" || m.ports.refreshError != m.tr("bypass.stale") ||
		m.bypassStatus() != m.tr("bypass.saved") || b.writes != 1 {
		t.Fatal("an external change was mistaken for confirmation of the saved list")
	}
	m.portsActivate("ports.cancel")
	m.openNetworkConfig("bypass")
	if m.ports.bypassOriginal.SystemBypass != "external.test" || m.ctrlCPortsDraft(&m.ports) {
		t.Fatal("reopening the editor did not use the latest external preference")
	}
}

func TestBypassPreviewCondensesOnlyCompleteMatches(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.Capabilities.SystemProxy.Supported = true
	m := bypassConfigModel(t, b)
	defer m.stopRuntime()
	m.locale = i18n.New(i18n.Chinese)
	m.height = 45
	view := func() string {
		doc, _, _ := m.portsDocument(68)
		return ansi.Strip(strings.Join(doc.lines, "\n"))
	}
	m.snapshot.TerminalBypass.Current = localproxy.Bypass
	m.portsActivate(terminalBypassSection)
	s := view()
	if strings.Count(s, "localhost") != 1 || !strings.Contains(s, m.tr("bypass.defaultsOnly")) || !strings.Contains(s, m.tr("bypass.matches")) ||
		strings.Contains(s, m.tr("bypass.inherited")) || strings.Contains(s, m.tr("bypass.terminalTiming")) {
		t.Fatalf("repeated default entries or missing comparison:\n%s", s)
	}
	m.ports.textarea(terminalBypassField).SetValue("build.example")
	s = view()
	if !strings.Contains(s, "build.example") || !strings.Contains(s, m.tr("bypass.terminalTiming")) || strings.Contains(s, m.tr("bypass.matches")) {
		t.Fatalf("draft change did not restore comparison:\n%s", s)
	}
	m.ports.textarea(terminalBypassField).SetValue("")
	m.snapshot.TerminalBypass.Hidden = true
	s = view()
	if strings.Contains(s, m.tr("bypass.matches")) || !strings.Contains(s, m.tr("bypass.hidden")) {
		t.Fatalf("partial observation reported a match:\n%s", s)
	}
	m.portsActivate(terminalBypassSection)
	m.portsActivate(systemBypassSection)
	m.snapshot.SystemProxy.Bypass = app.BypassPreview{Current: localproxy.Bypass, Reversed: true}
	s = view()
	if strings.Contains(s, m.tr("bypass.matches")) || !strings.Contains(s, m.tr("bypass.reversed")) {
		t.Fatalf("reversed rules reported a match:\n%s", s)
	}
	m.snapshot.SystemProxy.Bypass = app.BypassPreview{Inherited: "corp.example", Current: "old.example"}
	s = view()
	if !strings.Contains(s, m.tr("bypass.inherited")) || !strings.Contains(s, "old.example") || !strings.Contains(s, "corp.example") {
		t.Fatalf("missing inherited or current entries:\n%s", s)
	}
}

func TestBypassLANActionTracksLayout(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		for _, size := range [][2]int{{40, 16}, {80, 24}, {160, 45}} {
			m := bypassConfigModel(t, hostTUNBackend())
			m.locale = i18n.New(lang)
			m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m, _ = update(m, special(tea.KeyTab))
			hit := findTarget(t, m, "bypass.lan")
			line := ansi.Strip(strings.Split(m.screen, "\n")[hit.Y])
			if !strings.Contains(ansi.Cut(line, hit.X, hit.X+hit.W), m.tr("bypass.lan")) ||
				strings.Contains(line, "localhost") != (size[0] >= 80) {
				t.Fatalf("%s/%v: misplaced LAN action %q", lang, size, line)
			}
			m, _ = click(m, hit)
			if !strings.Contains(m.ports.textarea(bypassField).Value(), "192.168.0.0/16") {
				t.Fatalf("%s/%v: click missed the new location", lang, size)
			}
			m.stopRuntime()
		}
	}
}

func TestTerminalBypassWarningIncludesInheritedWildcard(t *testing.T) {
	b := hostTUNBackend()
	b.snapshot.TerminalBypass = app.BypassPreview{Inherited: "localhost,*", Current: "*", Custom: "work.test"}
	m := bypassConfigModel(t, b)
	defer m.stopRuntime()
	m.portsActivate(terminalBypassSection)
	doc, _, _ := m.portsDocument(100)
	if !strings.Contains(ansi.Strip(strings.Join(doc.lines, "\n")), m.tr("bypass.all")) {
		t.Fatal("inherited wildcard did not warn about direct connections")
	}
}
