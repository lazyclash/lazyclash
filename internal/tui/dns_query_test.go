package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestDNSQueryFromSettings(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m.closeNetwork()
	m.layout()
	calls := 0
	b.probeDNSIPv4 = func(name string, source app.ConfigSource) (app.DNSProbeResult, app.DNSProbeResult) {
		calls++
		if name != "test.example" || source == (app.ConfigSource{}) || source != m.snapshot.Source {
			t.Fatalf("query %q, source=%+v", name, source)
		}
		return app.DNSProbeResult{Status: "ok", Answer: "192.0.2.1, 192.0.2.2", Elapsed: 15 * time.Millisecond}, app.DNSProbeResult{Status: "timeout", Elapsed: 3 * time.Second}
	}
	m, _ = clickTarget(t, m, network.DNSQueryID)
	if m.network.Focus != "ports.dnsQuery" || m.network.Core != nil || hasAction(m.targets, "ports.save") || m.activateNetwork("ports.save") != nil {
		t.Fatal("query exposed a settings action")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Problem == "" || calls != 0 {
		t.Fatal("empty name accepted")
	}
	m, _ = update(m, paste("test.example"))
	active := true
	m.snapshot.Service.PID, m.snapshot.Service.StartTimestampMonotonic = 4242, 1
	m.snapshot.Source = app.ConfigSource{Installation: "test", Generation: m.snapshot.Generation, PID: 4242, Started: 1}
	m.snapshot.Service.Active, m.snapshot.TUN, m.snapshot.TUNActual = true, true, &active
	cmd := m.networkKey(special(tea.KeyEnter))
	if cmd == nil || m.activateNetwork("ports.dnsTest") != nil || m.busy {
		t.Fatal("query missing, blocking or duplicated")
	}
	m, _ = update(m, cmd())
	screen := ansi.Strip(m.screen)
	for _, want := range []string{"192.0.2.1", "192.0.2.2", m.tr("dns.elapsed", 15), m.tr("dns.probe.timeout"), m.tr("dns.elapsed", 3000)} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q: %s", want, screen)
		}
	}
	if strings.Contains(screen, "192.0.2.1,") {
		t.Fatal("addresses not split")
	}
	m, _ = clickTarget(t, m, "ports.cancel")
	if m.network.Open || m.focus != network.DNSQueryID || b.requests != 0 || calls != 1 {
		t.Fatal("lookup modified settings or lost focus")
	}
}

func TestDNSQueryLateSameName(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	open := func() { m.network = network.NewDNSQuery("test.example", nil); m.layout() }
	open()
	b.probeDNSIPv4 = func(_ string, source app.ConfigSource) (app.DNSProbeResult, app.DNSProbeResult) {
		if source != (app.ConfigSource{}) {
			t.Fatal("queried unconfirmed TUN")
		}
		return app.DNSProbeResult{Status: "empty", Elapsed: time.Millisecond}, app.DNSProbeResult{Status: "skipped", Elapsed: 99 * time.Millisecond}
	}
	old := m.activateNetwork("ports.dnsTest")()
	m, _ = update(m, key("x"), special(tea.KeyBackspace))
	second := m.activateNetwork("ports.dnsTest")()
	m.layout()
	m, _ = update(m, old)
	if !strings.Contains(ansi.Strip(m.screen), m.tr("dns.testing")) {
		t.Fatal("edited request replaced pending lookup")
	}
	m, _ = update(m, special(tea.KeyEsc))
	open()
	current := m.activateNetwork("ports.dnsTest")()
	m, _ = update(m, second)
	if m.activateNetwork("ports.dnsTest") != nil {
		t.Fatal("closed request replaced new lookup")
	}
	m, _ = update(m, current)
	screen := ansi.Strip(m.screen)
	if !strings.Contains(screen, m.tr("dns.probe.empty")) || !strings.Contains(screen, m.tr("dns.probe.skipped")) || strings.Contains(screen, m.tr("dns.elapsed", 99)) {
		t.Fatal(screen)
	}
}

func TestDNSDeleteResizeReturnsToCancel(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m.snapshot.DNSOverride.Enabled = true
	if err := m.snapshot.DNSOverride.SetRoutes([]mihomo.DNSRoute{{Domain: "test.example", Real: true}}); err != nil {
		t.Fatal(err)
	}
	m.network = network.NewCoreEditor(network.DNSOverrideID, m.snapshot, m.locale)
	m.activateNetwork("ports.dnsRoutes")
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	m, _ = update(m, size)
	const row = "ports.route.row.0"
	m, _ = clickTarget(t, m, row)
	m, _ = update(m, key("d"), special(tea.KeyTab))
	if m.network.Focus != "ports.route.confirm" {
		t.Fatal("could not select Delete")
	}
	m, _ = update(m, tea.WindowSizeMsg{Width: 16, Height: 5}, size)
	if m.network.Focus != "ports.route.cancel" {
		t.Fatal("a hidden delete confirmation kept destructive focus")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Focus != row || !hasAction(m.targets, row) || m.network.Changed() || b.requests != 0 {
		t.Fatal("Enter after resize removed the rule or saved settings")
	}
	m, _ = update(m, key("d"), special(tea.KeyTab), special(tea.KeyEnter))
	if hasAction(m.targets, row) || !m.network.Changed() || b.requests != 0 {
		t.Fatal("explicit confirmation should remove the rule from the draft only")
	}
}

func TestDNSQueryRuleReturnsToDraft(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	var rules []mihomo.DNSRoute
	for i := range 20 {
		rules = append(rules, mihomo.DNSRoute{Domain: fmt.Sprintf("host%d.example", i), Real: true})
	}
	rules[19].Domain = "+.example.org"
	if err := m.snapshot.DNSOverride.SetRoutes(rules); err != nil {
		t.Fatal(err)
	}
	m.snapshot.DNSDomains = []string{"base.example"}
	m.snapshot.DNSPolicies = []mihomo.DNSPolicySummary{{Domain: "base.example", ServerCount: 1, ServerSummary: "DoH", ServerSource: "global"}}
	m.network = network.NewCoreEditor(network.DNSOverrideID, m.snapshot, m.locale)
	m.width, m.height = 80, 24
	m.layout()
	m, _ = update(m, special(tea.KeyEnter))
	m.network.Textarea(network.NameserversID).SetValue("unsaved")
	m.activateNetwork("ports.dnsRoutes")
	for i, want := range []string{"host18.example", ""} {
		id := fmt.Sprintf("ports.route.row.%d", 18+i)
		m.network.Focus, m.network.Reveal = id, true
		m.layout()
		offset := m.network.Viewport.YOffset()
		if i == 0 {
			m, _ = update(m, key("m"))
		} else {
			r := findTarget(t, m, id)
			m, _ = update(m, tea.MouseClickMsg{X: r.X, Y: r.Y, Button: tea.MouseRight})
		}
		m, _ = clickTarget(t, m, "ports.route.query")
		if m.network.Kind != network.DNSQueryID || m.network.Field("ports.dnsQuery").Value() != want || m.network.Parent == nil || m.network.Changed() {
			t.Fatal("wrong DNS rule query")
		}
		if want == "" && !strings.Contains(ansi.Strip(m.screen), "example.org") {
			t.Fatal("missing suffix hint")
		}
		m, _ = update(m, special(tea.KeyEsc))
		if !m.network.Open || m.network.Focus != "ports.route.query" {
			t.Fatal("expected query action in restored rule menu")
		}
		m, _ = update(m, special(tea.KeyEsc))
		if m.network.Focus != id || m.network.Viewport.YOffset() != offset || m.network.Textarea(network.NameserversID).Value() != "unsaved" || !m.network.Changed() || b.requests != 0 {
			t.Fatalf("draft lost: %s offset=%d want %d", m.network.Focus, m.network.Viewport.YOffset(), offset)
		}
	}
}
