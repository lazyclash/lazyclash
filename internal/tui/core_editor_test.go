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
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func (f *fakeBackend) SaveCoreSettings(ctx context.Context, edit app.CoreSettingsEdit, confirmation *app.CoreRestartConfirmation) (*app.CoreRestartConfirmation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if edit.Generation != f.snapshot.Generation {
		return nil, errors.New("the settings changed")
	}
	if edit.IPv6 != "" {
		if f.setCoreSetting != nil {
			return nil, f.setCoreSetting(ctx, "ipv6", edit.IPv6)
		}
		next, err := f.snapshot.CoreSettings.With("ipv6", edit.IPv6)
		f.snapshot.CoreSettings = next
		return nil, err
	}
	if edit.DNS != nil {
		f.snapshot.DNSOverride = *edit.DNS
		return nil, nil
	}
	next, err := f.snapshot.CoreSettings.WithGeoSchedule(*edit.Geo)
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
	m.page, m.focus, m.width, m.height = "settings", id, 160, 45
	if id == network.GeoScheduleID {
		m.focus = settings.GeoManagerID
		m = openTestGeoManager(t, m)
		id = "geo.schedule"
	}
	m.layout()
	m, _ = clickTarget(t, m, id)
	if !m.network.Open || m.network.Focus != network.CoreEnabledID || m.busy {
		t.Fatal("core editor did not open on its first control")
	}
	return m, b
}

func submitCoreEdit(t *testing.T, m Model, button string) Model {
	t.Helper()
	m, cmd := clickTarget(t, m, button)
	if !m.busy || m.network.Step != "applying" {
		t.Fatal("save did not begin")
	}
	m, _ = update(m, profileJobMessage(t, cmd))
	return m
}

func TestCtrlCNetworkDraftWarnings(t *testing.T) {
	check := func(t *testing.T, m Model, hint string) {
		t.Helper()
		if got := assertCtrlCOnlyWarns(t, m).ctrlQuit.hint; got != hint {
			t.Errorf("%s/%s/%s: got %q, want %q", m.network.Kind, m.network.Step, m.network.Focus, got, hint)
		}
	}
	t.Run("schedule", func(t *testing.T) {
		m, _ := coreEditorModel(t, network.GeoScheduleID, true)
		check(t, m, ctrlCExitHint)
		m, _ = update(m, key("enter"))
		m.network.Field(network.GeoIntervalID).SetValue("0")
		check(t, m, ctrlCDiscardHint)
		if m.network.Problem != "" || m.network.Field(network.GeoIntervalID).Err != nil {
			t.Fatal("checking for a draft must not validate the form in place")
		}
		m.network.Field(network.GeoIntervalID).SetValue("17")
		check(t, m, ctrlCDiscardHint)
		m = submitCoreEdit(t, m, "ports.save")
		check(t, m, ctrlCDiscardHint)
		m, _ = update(m, special(tea.KeyEscape), special(tea.KeyEscape))
		check(t, m, ctrlCExitHint)
	})
	for _, id := range []string{network.GeoScheduleID, network.DNSOverrideID} {
		t.Run(id, func(t *testing.T) {
			m, b := coreEditorModel(t, id, true)
			check(t, m, ctrlCExitHint)
			m, _ = update(m, special(tea.KeyEnter))
			check(t, m, ctrlCDiscardHint)
			m, _ = update(m, special(tea.KeyEnter))
			check(t, m, ctrlCExitHint)
			m, _ = update(m, special(tea.KeyEnter))
			m = submitCoreEdit(t, m, "ports.save")
			check(t, m, ctrlCDiscardHint)
			b.snapshotErr = errors.New("readback failed")
			m = submitCoreEdit(t, m, "ports.apply")
			if !m.network.Applied || b.commits != 1 {
				t.Fatal("expected a committed result")
			}
			check(t, m, ctrlCExitHint)
		})
	}
	t.Run("tun", func(t *testing.T) {
		m, _ := tunEditorModel(t, mihomo.TUNSettings{})
		defer m.stopRuntime()
		m, _ = clickTarget(t, m, "tun.field.mtu")
		check(t, m, ctrlCExitHint)
		m, _ = update(m, key("5"))
		check(t, m, ctrlCDiscardHint)
		m, _ = update(m, special(tea.KeyBackspace))
		check(t, m, ctrlCExitHint)
		m, _ = update(m, key("5"), special(tea.KeyEscape))
		check(t, m, ctrlCExitHint)
	})
	t.Run("dns route and query", func(t *testing.T) {
		m, _ := coreEditorModel(t, network.DNSOverrideID, false)
		m.snapshot.DNSOverride.Enabled = true
		if err := m.snapshot.DNSOverride.SetRoutes([]mihomo.DNSRoute{{Domain: "test.example", Real: true}}); err != nil {
			t.Fatal(err)
		}
		m.network = network.NewCoreEditor(network.DNSOverrideID, m.snapshot, m.locale)
		m.layout()
		m, _ = clickTarget(t, m, "ports.dnsAdd")
		check(t, m, ctrlCExitHint)
		m, _ = update(m, paste("draft.example"))
		check(t, m, ctrlCDiscardHint)
		m, _ = update(m, special(tea.KeyEscape))
		m, _ = clickTarget(t, m, "ports.route.row.0")
		m, _ = update(m, key("m"))
		m, _ = clickTarget(t, m, "ports.route.query")
		m, _ = update(m, paste("x"))
		check(t, m, ctrlCExitHint)
		m.network.Parent.Textarea(network.NameserversID).SetValue("192.0.2.1")
		check(t, m, ctrlCDiscardHint)
		m.snapshot.Generation = "replacement"
		m.layout()
		check(t, m, ctrlCExitHint)
	})
}

func TestCtrlCRespectsHiddenNetworkEdits(t *testing.T) {
	for _, tc := range []struct {
		name, kind, field, value string
		edited                   bool
	}{
		{"upstreams", network.DNSOverrideID, network.NameserversID, "192.0.2.1", true},
		{"mode", network.DNSOverrideID, network.ModePrefix, "fake-ip", true},
		{"canceled route", network.DNSOverrideID, "ports.dnsAdd", "draft.example", false},
		{"interval", network.GeoScheduleID, network.GeoIntervalID, "17", true},
		{"invalid interval", network.GeoScheduleID, network.GeoIntervalID, "0", true},
		{"normalized interval", network.GeoScheduleID, network.GeoIntervalID, "0024", false},
		{"blank interval", network.GeoScheduleID, network.GeoIntervalID, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, b := coreEditorModel(t, tc.kind, false)
			initial := m.network.Core.Enabled
			m, _ = update(m, key("enter"), key("enter"))
			if m.network.Core.Enabled != initial || assertCtrlCOnlyWarns(t, m).ctrlQuit.hint != ctrlCExitHint {
				t.Fatal("toggling an untouched switch created a draft")
			}
			m, _ = update(m, key("enter"))
			switch tc.field {
			case network.NameserversID:
				m, _ = clickTarget(t, m, tc.field)
				m, _ = update(m, paste(tc.value))
			case network.ModePrefix:
				m, _ = clickTarget(t, m, tc.field+tc.value)
			case "ports.dnsAdd":
				m, _ = clickTarget(t, m, tc.field)
				m, _ = update(m, paste(tc.value), special(tea.KeyEscape))
			default:
				m.network.Field(tc.field).SetValue(tc.value)
			}
			m, _ = clickTarget(t, m, network.CoreEnabledID)
			want := ctrlCExitHint
			if tc.edited {
				want = ctrlCDiscardHint
			}
			if got := assertCtrlCOnlyWarns(t, m).ctrlQuit.hint; got != want {
				t.Errorf("hidden input warning %q, want %q", got, want)
			}
			m, _ = clickTarget(t, m, network.CoreEnabledID)
			if tc.edited {
				switch tc.field {
				case network.NameserversID:
					if m.network.Textarea(tc.field).Value() != tc.value {
						t.Fatal("missing upstream draft")
					}
				case network.ModePrefix:
					if m.network.Core.DNS.EnhancedMode != tc.value {
						t.Fatal("missing DNS mode draft")
					}
				default:
					if field := m.network.Field(tc.field); field.Value() != tc.value || field.Err != nil {
						t.Fatal("draft check modified or validated the hidden timer")
					}
				}
			}
			m, _ = clickTarget(t, m, network.CoreEnabledID)
			if tc.kind == network.DNSOverrideID && tc.edited {
				m = submitCoreEdit(t, m, "ports.save")
				if m.network.Open || b.commits != 1 || m.snapshot.DNSOverride.Enabled || m.ctrlCHasDraft() {
					t.Fatal("saving a preset applied it or left a draft")
				}
				return
			}
			m, _ = clickTarget(t, m, "ports.save")
			if m.busy || m.network.Open || b.requests != 0 || m.ctrlCHasDraft() {
				t.Fatal("saving while disabled must close without applying the hidden inputs")
			}
		})
	}
}

func TestGeoScheduleRestartReviewFromSettings(t *testing.T) {
	m, b := coreEditorModel(t, network.GeoScheduleID, true)
	m, _ = update(m, key("enter"))
	if !slices.Equal(m.network.Controls, []string{network.CoreEnabledID, network.GeoIntervalID, "ports.cancel", "ports.save"}) {
		t.Fatalf("unexpected keyboard order: %v", m.network.Controls)
	}
	m, _ = update(m, special(tea.KeyTab), tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, paste("11"))
	m = submitCoreEdit(t, m, "ports.save")
	if m.busy || !m.network.Open || m.network.Step != "review" || m.network.Focus != "ports.back" || b.commits != 0 {
		t.Fatal("restart did not wait for explicit confirmation")
	}
	for _, want := range []string{m.tr(network.GeoScheduleID), m.tr("settings.hours", "11"), m.tr("ports.restart_warning"), m.tr("ports.apply_restart")} {
		if !strings.Contains(ansi.Strip(m.screen), want) {
			t.Fatalf("confirmation lacks %q", want)
		}
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Step != "edit" || m.network.Field(network.GeoIntervalID).Value() != "11" || b.commits != 0 {
		t.Fatal("return to edit did not preserve interval")
	}
	m = submitCoreEdit(t, m, "ports.save")
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Step != "edit" || b.commits != 0 {
		t.Fatal("escape did not preserve the draft")
	}
	m = submitCoreEdit(t, m, "ports.save")
	m = submitCoreEdit(t, m, "ports.apply")
	if m.busy || m.network.Open || m.form != geoForm || m.geo.focus != "geo.schedule" || b.commits != 1 || m.snapshot.CoreSettings.GeoSchedule() != (mihomo.GeoSchedule{Enabled: true, Interval: "11"}) {
		t.Fatal("schedule was not committed together once")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.form != "" || m.focus != settings.GeoManagerID {
		t.Fatal("manager did not return to GEO data")
	}
}

func TestGeoSchedulePreservesInterval(t *testing.T) {
	m, b := coreEditorModel(t, network.GeoScheduleID, false)
	m, _ = update(m, key(" "))
	m.network.Field(network.GeoIntervalID).SetValue("17")
	m, _ = update(m, key(" "))
	if hasAction(m.targets, network.GeoIntervalID) || !strings.Contains(ansi.Strip(m.screen), m.tr("settings.hours", "24")) {
		t.Fatal("disabled interval did not show the saved value")
	}
	m, _ = update(m, key(" "))
	if m.network.Field(network.GeoIntervalID).Value() != "17" {
		t.Fatal("temporarily disabling the switch lost the draft")
	}
	for _, invalid := range []string{"", "0", "-1", "99999999"} {
		m.network.Field(network.GeoIntervalID).SetValue(invalid)
		m, _ = clickTarget(t, m, "ports.save")
		if m.network.Focus != network.GeoIntervalID || m.network.Problem == "" || m.busy || b.requests != 0 {
			t.Fatal("invalid interval submitted")
		}
	}
	m.network.Field(network.GeoIntervalID).SetValue("009")
	m = submitCoreEdit(t, m, "ports.save")
	if m.network.Open || m.snapshot.CoreSettings.GeoUpdateInterval != "9" || b.commits != 1 {
		t.Fatal("interval was not normalized")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnter))
	m = submitCoreEdit(t, m, "ports.save")
	if m.snapshot.CoreSettings.GeoAutoUpdate != "off" || m.snapshot.CoreSettings.GeoUpdateInterval != "9" || b.commits != 2 {
		t.Fatal("disable did not preserve the interval")
	}
}

func TestDNSOverrideTogglePreviewsBeforeSaving(t *testing.T) {
	const toggle = settings.DNSOverrideToggleID
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m, _ = update(m, special(tea.KeyEscape))
	saved := mihomo.DNSOverride{EnhancedMode: "redir-host", Nameservers: "192.0.2.53", IPv6: "off"}
	m.snapshot.DNSOverride, b.snapshot.DNSOverride = saved, saved
	m.layout()
	for _, on := range []bool{true, false} {
		m, _ = clickTarget(t, m, network.DNSOverrideID)
		if !m.network.Open || m.network.Core.DNS != saved || !m.network.Core.Enabled || m.network.Changed() {
			t.Fatal("the gear should open the saved DNS override unchanged")
		}
		m, _ = update(m, special(tea.KeyEscape))
		before := b.requests
		m, _ = clickTarget(t, m, toggle)
		preview := saved
		preview.Enabled = on
		if !m.network.Open || m.network.Kind != network.DNSOverrideID || m.network.Focus != network.CoreEnabledID ||
			!m.network.Core.Enabled || !m.network.Changed() || m.network.Core.DNS != preview || !hasAction(m.targets, network.NameserversID) {
			t.Fatalf("expected a populated DNS draft with enabled=%t", on)
		}
		m, _ = update(m, special(tea.KeyEscape))
		if m.network.Open || m.focus != toggle || b.requests != before || m.snapshot.DNSOverride != saved {
			t.Fatal("cancelling the toggle changed DNS or lost focus")
		}
		m, _ = update(m, special(tea.KeySpace))
		if !m.network.Open || m.network.Core.DNS.Enabled != on || b.requests != before {
			t.Fatal("Space should preview the change without saving")
		}
		m = submitCoreEdit(t, m, "ports.save")
		saved.Enabled = on
		if m.network.Open || m.focus != toggle || b.commits != before+1 || m.snapshot.DNSOverride != saved {
			t.Fatal("saving should only update the DNS switch and return focus to it")
		}
	}
}

func TestDNSOverrideEditor(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	if !hasAction(m.targets, network.NameserversID) || !hasAction(m.targets, network.ModePrefix+"fake-ip") {
		t.Fatal("the inactive preset must be editable")
	}
	m, _ = update(m, special(tea.KeyTab), special(tea.KeyRight))
	if m.network.Focus != network.ModePrefix+"fake-ip" || m.network.Core.DNS.EnhancedMode != "" {
		t.Fatal("arrow selected instead of moving focus")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyTab))
	if m.network.Focus != network.IPv6Prefix {
		t.Fatalf("Tab did not advance to the IPv6 group: %s", m.network.Focus)
	}
	m, _ = clickTarget(t, m, network.IPv6Prefix+"off")
	m, _ = update(m, special(tea.KeyTab))
	if m.network.Focus != network.NameserversID {
		t.Fatal("Tab did not advance to DNS servers")
	}
	m, _ = update(m, shiftTab())
	if m.network.Focus != network.IPv6Prefix+"off" {
		t.Fatal("Shift+Tab did not focus the chosen IPv6 value")
	}
	m, _ = clickTarget(t, m, network.NameserversID)
	m, _ = update(m, paste("192.0.2.1\ninvalid upstream"))
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Focus != network.NameserversID || m.network.Problem == "" || b.requests != 0 || m.network.Textarea(network.NameserversID).LineCount() != 2 {
		t.Fatal("invalid DNS draft escaped the dialog")
	}
	const servers = "192.0.2.1\nhttps://dns.example/dns-query#DIRECT"
	m.network.Textarea(network.NameserversID).SetValue(servers)
	b.reject = errors.New("rejected DNS configuration")
	m = submitCoreEdit(t, m, "ports.save")
	if !m.network.Open || m.network.Step != "edit" || m.network.Problem == "" || m.network.Textarea(network.NameserversID).Value() != servers {
		t.Fatal("rejected reload lost the draft")
	}
	b.reject = nil
	m = submitCoreEdit(t, m, "ports.save")
	want := mihomo.DNSOverride{EnhancedMode: "fake-ip", IPv6: "off", Nameservers: servers}
	if m.network.Open || m.focus != network.DNSOverrideID || b.commits != 1 || m.snapshot.DNSOverride != want || strings.Contains(m.screen, "dns.example") {
		t.Fatal("DNS save did not return to its gear")
	}
	m, _ = update(m, special(tea.KeyEnter))
	m, _ = clickTarget(t, m, network.CoreEnabledID)
	m = submitCoreEdit(t, m, "ports.save")
	want.DisableDNS = true
	if m.snapshot.DNSOverride != want || b.commits != 2 {
		t.Fatal("disabling DNS lost the saved fields")
	}
	m, _ = update(m, special(tea.KeyEnter), special(tea.KeyEnter))
	if m.network.Textarea(network.NameserversID).Value() != servers {
		t.Fatal("re-enabled editor lost its saved DNS")
	}
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Open || m.snapshot.DNSOverride != want || b.commits != 2 {
		t.Fatal("cancel changed DNS")
	}
}

func TestDNSOverrideReviewRequiresExplicitConfirmation(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, true)
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickTarget(t, m, settings.DNSOverrideToggleID)
	m.network.Textarea(network.NameserversID).SetValue("https://example.invalid/private-path")
	m = submitCoreEdit(t, m, "ports.save")
	if m.network.Step != "review" || m.network.Focus != "ports.back" || strings.Contains(m.screen, "private-path") || b.commits != 0 {
		t.Fatal("restart confirmation was unsafe or disclosed a private server path")
	}
	text := ansi.Strip(m.screen)
	if strings.Contains(text, m.tr("dns.bootstrap")) || strings.Contains(text, m.tr("dns.proxy")) {
		t.Fatal("review included advanced servers that were never set")
	}
	m, _ = update(m, shiftTab())
	if m.network.Focus != "ports.apply" {
		t.Fatal("reverse footer traversal broke")
	}
	m = submitCoreEdit(t, m, "ports.apply")
	if m.network.Open || !m.snapshot.DNSOverride.Enabled || b.commits != 1 {
		t.Fatal("confirmed DNS edit failed")
	}
}

func TestDNSOverrideReviewClearedAdvancedServers(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		t.Run(language, func(t *testing.T) {
			m, b := coreEditorModel(t, network.DNSOverrideID, true)
			m.locale = i18n.New(language)
			saved := mihomo.DNSOverride{
				Enabled: true, EnhancedMode: "fake-ip", IPv6: "off", Nameservers: "192.0.2.1",
				Bootstrap: "192.0.2.2", ProxyDNS: "192.0.2.3",
			}
			m.snapshot.DNSOverride, b.snapshot.DNSOverride = saved, saved
			m.network = network.NewCoreEditor(network.DNSOverrideID, m.snapshot, m.locale)
			m.width, m.height = 40, 24
			m.layout()
			m.network.Textarea("ports.dnsBootstrap").SetValue("")
			m.network.Textarea("ports.dnsProxy").SetValue("")
			m = submitCoreEdit(t, m, "ports.save")
			m, _ = update(m, special(tea.KeyPgDown))
			assertScreen(t, m, 40, 24)
			text := ansi.Strip(m.screen)
			if !strings.Contains(text, m.tr("dns.bootstrap")) || !strings.Contains(text, m.tr("dns.proxy")) ||
				strings.Count(text, m.tr("dns.inherit")) != 2 || strings.Contains(text, "192.0.2.") {
				t.Fatal("review must show both released DNS settings without exposing addresses")
			}
			m, _ = update(m, special(tea.KeyEscape))
			if m.network.Step != "edit" || b.commits != 0 || b.snapshot.DNSOverride != saved {
				t.Fatal("returning to edit changed the saved DNS settings")
			}
			m = submitCoreEdit(t, m, "ports.save")
			m = submitCoreEdit(t, m, "ports.apply")
			saved.Bootstrap, saved.ProxyDNS = "", ""
			if m.network.Open || b.commits != 1 || m.snapshot.DNSOverride != saved {
				t.Fatal("confirmation did not release exactly the two advanced DNS settings")
			}
		})
	}
}

func TestCoreEditorRejectsAReplacedGeneration(t *testing.T) {
	for _, review := range []bool{false, true} {
		m, b := coreEditorModel(t, network.DNSOverrideID, review)
		m, _ = update(m, special(tea.KeyEnter))
		m.network.Textarea(network.NameserversID).SetValue("https://example.invalid/private-path")
		if review {
			m = submitCoreEdit(t, m, "ports.save")
		}
		m.snapshot.Generation = "new-generation"
		m.layout()
		doc, _, _ := m.networkDocument(120)
		if m.network.Focus != "ports.done" || hasAction(m.targets, "ports.apply") || hasAction(m.targets, "ports.save") ||
			strings.Contains(ansi.Strip(m.screen), "private-path") || !slices.Contains(doc.Lines, m.tr("diagnostic.settings.coreEditChanged")) {
			t.Fatal("a previous generation's DNS draft is still actionable or visible")
		}
		m, _ = update(m, special(tea.KeyEnter))
		if m.network.Open || b.commits != 0 {
			t.Fatal("dismissal applied a stale DNS edit")
		}
	}
}

func TestCoreEditorSavedWithRefreshFailure(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m, _ = update(m, special(tea.KeyEnter))
	b.snapshotErr = errors.New("unable to refresh")
	m = submitCoreEdit(t, m, "ports.save")
	m.snapshot.Generation = "newly-committed"
	m.layout()
	doc, _, _ := m.networkDocument(120)
	got := ansi.Strip(strings.Join(doc.Lines, "\n"))
	if b.commits != 1 || strings.Contains(got, m.tr("ports.unchanged")) ||
		!strings.Contains(got, m.tr("settings.coreSaved", m.tr(network.DNSOverrideID))) ||
		!strings.Contains(got, m.tr("ports.refresh_failed")) || hasAction(m.targets, "ports.retry") {
		t.Fatal("a committed core setting was misreported or could be submitted twice")
	}
}

func TestCoreEditorDropsFailedDraftBeforeRetryAfterReplacement(t *testing.T) {
	for _, when := range []string{"layout", "dispatch"} {
		t.Run(when, func(t *testing.T) {
			m, b := coreEditorModel(t, network.DNSOverrideID, false)
			m, _ = update(m, special(tea.KeyEnter))
			m.network.Textarea(network.NameserversID).SetValue("https://example.invalid/private-path")
			b.reject, b.snapshotErr = errors.New("commit failed"), errors.New("read failed")
			m = submitCoreEdit(t, m, "ports.save")
			if m.network.Applied || !hasAction(m.targets, "ports.retry") || b.requests != 1 {
				t.Fatal("expected a retryable failed edit")
			}
			m.snapshot.Generation = "replacement"
			if when == "layout" {
				m.layout()
				if hasAction(m.targets, "ports.retry") || strings.Contains(m.screen, "private-path") {
					t.Fatal("stale result still offers retry or exposes the private draft")
				}
			}
			if m.activateNetwork("ports.retry") != nil || m.busy || b.requests != 1 || m.network.Step != "stale" || m.network.Focus != "ports.done" ||
				m.network.Core.Edit.DNS != nil || m.network.Access.Areas != nil {
				t.Fatal("retry kept a superseded DNS draft or scheduled a new write")
			}
		})
	}
}
