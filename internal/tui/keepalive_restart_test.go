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
	"github.com/nelvko/lazyclash/internal/mihomo"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func (f *fakeBackend) SaveCoreSettings(ctx context.Context, edit app.CoreSettingsEdit, confirmation *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if edit.Generation != f.snapshot.Generation {
		return nil, errors.New("the settings changed")
	}
	if edit.DNS != nil {
		f.snapshot.DNSOverride = *edit.DNS
		return nil, nil
	}
	next, err := f.snapshot.CoreSettings.WithKeepAlive(*edit.KeepAlive)
	f.snapshot.CoreSettings = next
	return nil, err
}

type coreEditBackend struct {
	*fakeBackend
	restart           bool
	requests, commits int
	reject            error
}

func (b *coreEditBackend) SaveCoreSettings(ctx context.Context, edit app.CoreSettingsEdit, confirmation *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	b.requests++
	if b.reject != nil {
		return nil, b.reject
	}
	if b.restart && confirmation == nil {
		return &app.CoreRestartConfirmation{}, nil
	}
	result, err := b.fakeBackend.SaveCoreSettings(ctx, edit, confirmation)
	if err == nil {
		b.commits++
	}
	return result, err
}

func coreEditorModel(t *testing.T, id string, restart bool) (Model, *coreEditBackend) {
	t.Helper()
	s := settingsTestSnapshot()
	s.Generation = "settings-editor"
	s.Service.Active = restart
	if restart {
		s.Service.State, s.Service.PID = "active", 4242
	}
	b := &coreEditBackend{fakeBackend: &fakeBackend{snapshot: s}, restart: restart}
	m := ready(b.fakeBackend)
	directionCleanup(t, &m)
	m.backend = b
	m.page, m.settings.Tab, m.focus, m.width, m.height = "settings", settingspage.Network, id, 160, 45
	m.layout()
	m, _ = click(m, findTarget(t, m, id))
	if !m.ports.open || m.ports.focus != coreEnabledID || m.busy {
		t.Fatal("core editor did not open on its first control")
	}
	return m, b
}

func submitCoreEdit(t *testing.T, m Model, button string) Model {
	t.Helper()
	m, cmd := click(m, findTarget(t, m, button))
	if !m.busy || m.ports.step != "applying" {
		t.Fatal("save did not begin")
	}
	m, _ = update(m, profileJobMessage(t, cmd))
	return m
}

func TestKeepAliveRestartReviewFromSettings(t *testing.T) {
	m, b := coreEditorModel(t, keepAliveID, true)
	if !slices.Equal(m.ports.controls, []string{coreEnabledID, idleID, intervalID, "ports.cancel", "ports.save"}) {
		t.Fatalf("unexpected keyboard order: %v", m.ports.controls)
	}
	for _, v := range []string{"3", "11"} {
		m, _ = update(m, special(tea.KeyTab))
		m, _ = update(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
		m, _ = update(m, tea.PasteMsg{Content: v})
	}
	m = submitCoreEdit(t, m, "ports.save")
	if m.busy || !m.ports.open || m.ports.step != "review" || m.ports.focus != "ports.back" || b.commits != 0 {
		t.Fatal("restart did not wait for explicit confirmation")
	}
	for _, want := range []string{m.tr("settings.keepAliveRestartTitle"), m.tr("settings.seconds", "3"), m.tr("settings.seconds", "11"), m.tr("ports.restart_warning"), m.tr("ports.apply_restart")} {
		if !strings.Contains(ansi.Strip(m.screen), want) {
			t.Fatalf("confirmation lacks %q", want)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.ports.step != "edit" || m.ports.field(idleID).Value() != "3" || m.ports.field(intervalID).Value() != "11" || b.commits != 0 {
		t.Fatal("return to edit did not preserve timers")
	}
	m = submitCoreEdit(t, m, "ports.save")
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.step != "edit" || b.commits != 0 {
		t.Fatal("escape did not preserve the draft")
	}
	m = submitCoreEdit(t, m, "ports.save")
	m = submitCoreEdit(t, m, "ports.apply")
	if m.busy || m.ports.open || m.focus != keepAliveID || b.commits != 1 || m.snapshot.CoreSettings.KeepAlive() != (mihomo.KeepAliveSettings{Enabled: true, Idle: "3", Interval: "11"}) {
		t.Fatal("core settings were not committed together once")
	}
}

func TestKeepAliveDisabledAndEmptyFieldsPreserveTimers(t *testing.T) {
	m, b := coreEditorModel(t, keepAliveID, false)
	m.ports.field(idleID).SetValue("17")
	m, _ = update(m, key(" "))
	if m.ports.field(idleID) != nil || hasAction(m.targets, intervalID) || !strings.Contains(ansi.Strip(m.screen), m.tr("settings.seconds", "15")) {
		t.Fatal("disabled fields are not read-only saved timers")
	}
	m, _ = update(m, key(" "))
	if m.ports.field(idleID).Value() != "17" {
		t.Fatal("temporarily disabling the switch lost the draft")
	}
	m.ports.field(idleID).SetValue("")
	m.ports.field(intervalID).SetValue("0")
	m, _ = click(m, findTarget(t, m, "ports.save"))
	if m.ports.focus != intervalID || m.ports.err == "" || m.busy || b.requests != 0 {
		t.Fatal("invalid interval submitted")
	}
	m.ports.field(intervalID).SetValue("009")
	m = submitCoreEdit(t, m, "ports.save")
	if m.ports.open || m.snapshot.CoreSettings.KeepAliveIdle != "15" || m.snapshot.CoreSettings.KeepAliveInterval != "9" || b.commits != 1 {
		t.Fatal("blank idle timer was not preserved")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyEnter))
	m = submitCoreEdit(t, m, "ports.save")
	if m.snapshot.CoreSettings.DisableKeepAlive != "on" || m.snapshot.CoreSettings.KeepAliveInterval != "9" || b.commits != 2 {
		t.Fatal("disable did not preserve timer values")
	}
}

func TestDNSOverrideEditor(t *testing.T) {
	m, b := coreEditorModel(t, dnsOverrideID, false)
	if hasAction(m.targets, nameserversID) || hasAction(m.targets, modePrefix+"fake-ip") {
		t.Fatal("disabled settings exposed controls")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyTab))
	m, _ = update(m, special(tea.KeyRight))
	if m.ports.focus != modePrefix+"fake-ip" || m.ports.core.dns.EnhancedMode != "" {
		t.Fatal("arrow selected instead of moving focus")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyTab))
	if m.ports.focus != ipv6Prefix {
		t.Fatalf("Tab did not advance to the IPv6 group: %s", m.ports.focus)
	}
	m, _ = click(m, findTarget(t, m, ipv6Prefix+"off"))
	m, _ = update(m, special(tea.KeyTab))
	if m.ports.focus != nameserversID {
		t.Fatal("Tab did not advance to DNS servers")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.ports.focus != ipv6Prefix+"off" {
		t.Fatal("Shift+Tab did not focus the chosen IPv6 value")
	}
	m, _ = click(m, findTarget(t, m, nameserversID))
	m, _ = update(m, tea.PasteMsg{Content: "192.0.2.1\ninvalid upstream"})
	m, _ = click(m, findTarget(t, m, "ports.save"))
	if m.ports.focus != nameserversID || m.ports.err == "" || b.requests != 0 || m.ports.textarea(nameserversID).LineCount() != 2 {
		t.Fatal("invalid DNS draft escaped the dialog")
	}
	const servers = "192.0.2.1\nhttps://dns.example/dns-query#DIRECT"
	m.ports.textarea(nameserversID).SetValue(servers)
	b.reject = errors.New("rejected DNS configuration")
	m = submitCoreEdit(t, m, "ports.save")
	if !m.ports.open || m.ports.step != "edit" || m.ports.err == "" || m.ports.textarea(nameserversID).Value() != servers {
		t.Fatal("rejected reload lost the draft")
	}
	b.reject = nil
	m = submitCoreEdit(t, m, "ports.save")
	want := mihomo.DNSOverride{Enabled: true, EnhancedMode: "fake-ip", IPv6: "off", Nameservers: servers}
	if m.ports.open || m.focus != dnsOverrideID || b.commits != 1 || m.snapshot.DNSOverride != want || strings.Contains(m.screen, "dns.example") {
		t.Fatal("DNS save did not return to its summary")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = click(m, findTarget(t, m, coreEnabledID))
	m = submitCoreEdit(t, m, "ports.save")
	want.Enabled = false
	if m.snapshot.DNSOverride != want || b.commits != 2 {
		t.Fatal("disabling DNS lost the saved fields")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = update(m, special(tea.KeyEnter))
	if m.ports.textarea(nameserversID).Value() != servers {
		t.Fatal("re-enabled editor lost its saved DNS")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.ports.open || m.snapshot.DNSOverride != want || b.commits != 2 {
		t.Fatal("cancel changed DNS")
	}
}

func TestDNSOverrideReviewRequiresExplicitConfirmation(t *testing.T) {
	m, b := coreEditorModel(t, dnsOverrideID, true)
	m, _ = update(m, special(tea.KeyEnter))
	m.ports.textarea(nameserversID).SetValue("https://example.invalid/private-path")
	m = submitCoreEdit(t, m, "ports.save")
	if m.ports.step != "review" || m.ports.focus != "ports.back" || strings.Contains(m.screen, "private-path") || b.commits != 0 {
		t.Fatal("restart confirmation was unsafe or disclosed a private server path")
	}
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.ports.focus != "ports.apply" {
		t.Fatal("reverse footer traversal broke")
	}
	m = submitCoreEdit(t, m, "ports.apply")
	if m.ports.open || !m.snapshot.DNSOverride.Enabled || b.commits != 1 {
		t.Fatal("confirmed DNS edit failed")
	}
}

func TestCoreEditorRejectsAReplacedGeneration(t *testing.T) {
	for _, review := range []bool{false, true} {
		m, b := coreEditorModel(t, dnsOverrideID, review)
		m, _ = update(m, special(tea.KeyEnter))
		m.ports.textarea(nameserversID).SetValue("https://example.invalid/private-path")
		if review {
			m = submitCoreEdit(t, m, "ports.save")
		}
		m.snapshot.Generation = "new-generation"
		m.layout()
		doc, _, _ := m.portsDocument(120)
		if m.ports.focus != "ports.done" || hasAction(m.targets, "ports.apply") || hasAction(m.targets, "ports.save") ||
			strings.Contains(ansi.Strip(m.screen), "private-path") || !slices.Contains(doc.lines, m.tr("diagnostic.settings.coreEditChanged")) {
			t.Fatal("a previous generation's DNS draft is still actionable or visible")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.ports.open || b.commits != 0 {
			t.Fatal("dismissal applied a stale DNS edit")
		}
	}
}

func TestCoreEditorSavedWithRefreshFailure(t *testing.T) {
	m, b := coreEditorModel(t, dnsOverrideID, false)
	m, _ = update(m, special(tea.KeyEnter))
	b.snapshotErr = errors.New("unable to refresh")
	m = submitCoreEdit(t, m, "ports.save")
	m.snapshot.Generation = "newly-committed"
	m.layout()
	doc, _, _ := m.portsDocument(120)
	got := ansi.Strip(strings.Join(doc.lines, "\n"))
	if b.commits != 1 || strings.Contains(got, m.tr("ports.unchanged")) ||
		!strings.Contains(got, m.tr("settings.coreSaved", m.tr(dnsOverrideID))) ||
		!strings.Contains(got, m.tr("ports.refresh_failed")) || hasAction(m.targets, "ports.retry") {
		t.Fatal("a committed core setting was misreported or could be submitted twice")
	}
}

func TestCoreEditorDropsFailedDraftBeforeRetryAfterReplacement(t *testing.T) {
	for _, when := range []string{"layout", "dispatch"} {
		t.Run(when, func(t *testing.T) {
			m, b := coreEditorModel(t, dnsOverrideID, false)
			m, _ = update(m, special(tea.KeyEnter))
			m.ports.textarea(nameserversID).SetValue("https://example.invalid/private-path")
			b.reject, b.snapshotErr = errors.New("commit failed"), errors.New("read failed")
			m = submitCoreEdit(t, m, "ports.save")
			if m.ports.applied || !hasAction(m.targets, "ports.retry") || b.requests != 1 {
				t.Fatal("expected a retryable failed edit")
			}
			m.snapshot.Generation = "replacement"
			if when == "layout" {
				m.layout()
				if hasAction(m.targets, "ports.retry") || strings.Contains(m.screen, "private-path") {
					t.Fatal("stale result still offers retry or exposes the private draft")
				}
			}
			if m.portsActivate("ports.retry") != nil || m.busy || b.requests != 1 || m.ports.step != "stale" || m.ports.focus != "ports.done" ||
				m.ports.core.edit.DNS != nil || m.ports.access.areas != nil {
				t.Fatal("retry kept a superseded DNS draft or scheduled a new write")
			}
		})
	}
}
