package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func replaceDNSYAML(t *testing.T, m Model, text string) Model {
	t.Helper()
	editor := m.profileYAMLEditor(network.DNSYAMLID)
	if editor == nil || m.network.Focus != network.DNSYAMLID {
		t.Fatal("DNS document does not have focus")
	}
	editor.SelectAll()
	m, _ = update(m, paste(text))
	if editor.Value() != text {
		t.Fatal("DNS paste changed the input")
	}
	return m
}

func TestDNSModeButtonStaysInHeader(t *testing.T) {
	for _, width := range []int{40, 80, 160} {
		m, _ := coreEditorModel(t, network.DNSOverrideID, false)
		m.width, m.height = width, 24
		m.layout()
		button := findTarget(t, m, network.DNSModeID)
		check := func(label string) {
			t.Helper()
			hit := findTarget(t, m, network.DNSModeID)
			if hit.X != button.X || hit.Y != button.Y || hit.W != button.W ||
				hit.X <= width/2 || hit.Y >= m.network.BodyBounds.Y ||
				!strings.Contains(settingsPaintedTarget(t, m.screen, m.targets, network.DNSModeID), m.tr(label)) {
				t.Fatalf("width %d: missing or misplaced mode button", width)
			}
			for _, id := range []string{"ports.cancel", network.DNSQueryID, "ports.save"} {
				if action := findTarget(t, m, id); action.Y <= hit.Y || action.X+action.W > width {
					t.Fatalf("width %d: misplaced footer button %s", width, id)
				}
			}
		}
		check("yaml_editor.yaml")
		m, _ = update(m, special(tea.KeySpace), special(tea.KeyPgDown))
		check("yaml_editor.yaml")
		m, _ = update(m, shiftTab())
		if m.network.Focus != network.DNSModeID {
			t.Fatal("Shift+Tab from the first field did not reach the header")
		}
		m, _ = update(m, special(tea.KeyEnter))
		check("yaml_editor.form")
		if m.network.Focus != network.DNSYAMLID || !strings.Contains(ansi.Strip(m.screen), m.tr("yaml_editor.draft")) {
			t.Fatal("the document did not receive focus or the unsaved indicator was hidden")
		}
		m, _ = clickTarget(t, m, network.DNSModeID)
		check("yaml_editor.yaml")
		if m.network.Focus != network.CoreEnabledID || m.network.Core.Enabled {
			t.Fatal("the header action did not restore the edited form")
		}
		m, _ = update(m, special(tea.KeySpace))
		if m.network.Changed() || strings.Contains(ansi.Strip(m.screen), m.tr("yaml_editor.draft")) {
			t.Fatal("reverting the form after a round trip left a stale unsaved indicator")
		}
	}
}

func TestDNSYAMLPresetRoundTrip(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m, _ = clickTarget(t, m, network.DNSModeID)
	if m.network.Changed() || hasAction(m.targets, network.CoreEnabledID) || !hasAction(m.targets, network.DNSYAMLID) {
		t.Fatal("opening the YAML view changed the preset or left form controls visible")
	}
	m, _ = update(m, special(tea.KeyF2))
	if m.network.Changed() || m.network.Focus != network.CoreEnabledID {
		t.Fatal("viewing the generated YAML marked the form as edited")
	}
	m, _ = update(m, special(tea.KeyF2))
	const source = `dns:
  enable: false
  enhanced-mode: redir-host
  ipv6: false
  prefer-h3: true # custom
  nameserver: [192.0.2.12]
  fallback: [192.0.2.13]
  nameserver-policy:
    lab.example: 192.0.2.14
    geosite:cn: 192.0.2.15
`
	m = replaceDNSYAML(t, m, source)
	if !m.network.Changed() {
		t.Fatal("YAML edits did not mark the preset as changed")
	}
	editor := m.network.Core.YAML
	m, _ = clickTarget(t, m, network.DNSQueryID)
	m, _ = update(m, special(tea.KeyEscape))
	if m.network.Core.YAML != editor || editor.Value() != source || m.network.Focus != network.DNSQueryID {
		t.Fatal("lookup lost the document")
	}
	m, _ = clickTarget(t, m, network.DNSModeID)
	c := m.network.Core
	if c.YAML != nil || c.Enabled || c.DNS.Enabled || c.DNS.IPv6 != "off" || c.DNS.EnhancedMode != "redir-host" ||
		m.network.Textarea(network.NameserversID).Value() != "192.0.2.12" || !strings.Contains(m.screen, "lab.example") {
		t.Fatal("the visual form did not reflect the YAML")
	}
	m, _ = clickTarget(t, m, network.CoreEnabledID)
	m.network.Textarea(network.NameserversID).SetValue("192.0.2.10")
	m, _ = update(m, special(tea.KeyF2))
	raw := m.network.Core.YAML.Value()
	for _, field := range []string{"enable: true", "192.0.2.10", "prefer-h3: true # custom", "192.0.2.13", "geosite:cn"} {
		if !strings.Contains(raw, field) {
			t.Errorf("missing %q after a visual edit", field)
		}
	}
	m, cmd := update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil || !m.busy {
		t.Fatal("Ctrl+S did not save the YAML document")
	}
	m, _ = update(m, profileJobMessage(t, cmd))
	saved := m.snapshot.DNSOverride
	if m.network.Open || m.focus != network.DNSOverrideID || b.commits != 1 || saved.Enabled ||
		saved.DisableDNS || saved.YAML != raw || saved.Nameservers != "192.0.2.10" {
		t.Fatal("saving an inactive preset changed the outer switch or lost data")
	}
	m, _ = clickTarget(t, m, settings.DNSOverrideToggleID)
	m, _ = update(m, special(tea.KeyF2))
	if m.network.Core.YAML.Value() != raw || !m.network.Core.DNS.Enabled {
		t.Fatal("activation changed the saved DNS preset")
	}
	m = submitCoreEdit(t, m, "ports.save")
	saved.Enabled = true
	if m.snapshot.DNSOverride != saved || b.commits != 2 {
		t.Fatal("activation did not reuse the preset")
	}
}

func TestDNSYAMLValidationAndRecovery(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, false)
	m, _ = update(m, special(tea.KeyF2))
	original := m.network.Core.YAML.Value()
	const bad = "dns: {enable: true}\nsecret: private-value\n"
	m = replaceDNSYAML(t, m, bad)
	for _, action := range []string{network.DNSModeID, "ports.save"} {
		m, _ = clickTarget(t, m, action)
		if m.network.Focus != network.DNSYAMLID || m.network.Problem == "" || strings.Contains(m.network.Problem, "private-value") ||
			m.network.Core.YAML.Value() != bad || b.requests != 0 {
			t.Fatal("invalid YAML was discarded, disclosed, or submitted")
		}
	}
	const valid = "dns:\n  enable: false\n  fallback: [192.0.2.50]\n"
	m = replaceDNSYAML(t, m, valid)
	b.reject = errors.New("rejected DNS configuration")
	m = submitCoreEdit(t, m, "ports.save")
	if m.network.Problem == "" || m.network.Core.YAML.Value() != valid {
		t.Fatal("a rejected save lost the document")
	}
	m = replaceDNSYAML(t, m, original)
	if m.network.Changed() {
		t.Fatal("reverting a rejected change left a stale draft")
	}
	m = replaceDNSYAML(t, m, valid)
	m.snapshot.Generation = "another-generation"
	m.layout()
	if m.network.Step != "stale" || hasAction(m.targets, "ports.save") || strings.Contains(m.screen, "192.0.2.50") || b.commits != 0 {
		t.Fatal("generation change left a private DNS draft visible or actionable")
	}
}

func TestDNSYAMLReviewUsesCurrentDocument(t *testing.T) {
	m, b := coreEditorModel(t, network.DNSOverrideID, true)
	m, _ = update(m, special(tea.KeyEscape))
	m, _ = clickTarget(t, m, settings.DNSOverrideToggleID)
	m, _ = update(m, special(tea.KeyF2))
	const draft = "dns:\n  enable: false\n  enhanced-mode: redir-host\n  fallback: [https://dns.example/private-path]\n"
	m = replaceDNSYAML(t, m, draft)
	m = submitCoreEdit(t, m, "ports.save")
	text := ansi.Strip(m.screen)
	if m.network.Step != "review" || m.network.Focus != "ports.back" || b.commits != 0 ||
		!strings.Contains(text, "redir-host") || strings.Contains(text, "private-path") || !m.network.Core.Edit.DNS.DisableDNS {
		t.Fatal("the review used stale fields, exposed YAML or applied the override")
	}
	m, _ = update(m, special(tea.KeyEnter))
	if m.network.Focus != network.DNSYAMLID || m.network.Core.YAML.Value() != draft {
		t.Fatal("returning from review lost the editor")
	}
}
