package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/panels/network"
)

func TestNetworkYAMLKeepsFrameAcrossModes(t *testing.T) {
	for _, mode := range []string{network.TUNModeID, network.DNSModeID} {
		t.Run(mode, func(t *testing.T) {
			var m Model
			input := network.TUNYAMLID
			if mode == network.TUNModeID {
				m, _ = tunEditorModel(t, mihomo.TUNSettings{})
				defer m.stopRuntime()
			} else {
				m, _ = coreEditorModel(t, network.DNSOverrideID, false)
				input = network.DNSYAMLID
			}
			for _, lang := range []string{i18n.Chinese, i18n.English} {
				m.locale = i18n.New(lang)
				for _, size := range [][2]int{{180, 70}, {160, 45}, {120, 36}, {80, 24}, {40, 24}, {24, 16}} {
					m, _ = update(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					header, footer := findTarget(t, m, mode), findTarget(t, m, "ports.cancel")
					body := m.network.BodyBounds
					check := func(label string) {
						t.Helper()
						assertScreen(t, m, size[0], size[1])
						if findTarget(t, m, mode) != header || findTarget(t, m, "ports.cancel") != footer ||
							m.network.BodyBounds != body || !strings.Contains(settingsPaintedTarget(t, m.screen, m.targets, mode), label) {
							t.Fatalf("%s %v: header, footer or dialog bounds moved in %s mode\n%s", lang, size, label, ansi.Strip(m.screen))
						}
					}
					check("YAML")
					m, _ = update(m, special(tea.KeyF2))
					check(m.tr("yaml_editor.form"))
					if m.network.Focus != input || !hasAction(m.targets, input) || m.network.Changed() || m.ctrlCHasDraft() {
						t.Fatalf("%s %v: editor hidden or clean draft marked dirty, focus %q\n%s", lang, size, m.network.Focus, ansi.Strip(m.screen))
					}
					m, _ = clickTarget(t, m, mode)
					check("YAML")
					if m.network.Focus != m.network.FirstField() || hasAction(m.targets, input) || m.network.Changed() {
						t.Fatalf("%s %v: form did not regain focus cleanly", lang, size)
					}
				}
			}
		})
	}
}

func replaceTUNYAML(t *testing.T, m Model, text string) Model {
	t.Helper()
	editor := m.profileYAMLEditor(network.TUNYAMLID)
	if editor == nil || m.network.Focus != network.TUNYAMLID {
		t.Fatalf("missing focused TUN document, focus %q", m.network.Focus)
	}
	m, _ = update(m, tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}, paste(text))
	if editor.Value() != text {
		t.Fatal("TUN paste changed the input")
	}
	return m
}

func TestTUNYAMLFormAndReviewUseOneDraft(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{MTU: 1420})
	defer m.stopRuntime()
	original := m.snapshot.TUNReview()
	m, _ = update(m, paste("Vpn1"))
	for range m.network.Controls {
		m, _ = update(m, shiftTab())
		if m.network.Focus == network.TUNModeID {
			break
		}
	}
	if m.network.Focus != network.TUNModeID {
		t.Fatalf("header not reachable before permission row, focus %q", m.network.Focus)
	}
	m, _ = update(m, special(tea.KeyEnter))
	source := m.network.TUN.YAML.Value()
	if !strings.Contains(source, "device: Vpn1") || !strings.Contains(source, "mtu: 1420") ||
		strings.Contains(source, "enable:") || strings.Contains(source, "stack:") || !m.ctrlCHasDraft() ||
		hasAction(m.targets, "tun.field.device") || !strings.Contains(ansi.Strip(m.screen), m.tr("yaml_editor.draft")) {
		t.Fatal("YAML must reflect only the explicit choices, including pending input")
	}

	const edited = "tun:\n  stack: mixed # custom\n  strict-route: false\n  dns-hijack: []\n  route-exclude-address: [192.0.2.0/24]\n"
	m = replaceTUNYAML(t, m, edited)
	m, _ = update(m, tea.KeyPressMsg{Code: tea.KeyF2, IsRepeat: true}, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl, IsRepeat: true})
	if m.network.Step != "edit" || m.network.Focus != network.TUNYAMLID {
		t.Fatal("repeated shortcut submitted the draft or switched modes")
	}
	m, _ = clickTarget(t, m, network.TUNModeID)
	if m.network.TUN.YAML != nil || m.network.Field("tun.field.mtu").Value() != "" || m.network.Field("tun.field.device").Value() != "" ||
		m.network.Textarea("tun.field.dns-hijack").Value() != "" || m.network.Textarea("tun.field.route-exclude-address").Value() != "192.0.2.0/24" {
		t.Fatal("the form ignored the removed fields or the explicit lists")
	}
	m, _ = update(m, paste("Vpn2"), special(tea.KeyF2))
	raw := m.network.TUN.YAML.Value()
	if !strings.Contains(raw, "device: Vpn2") || !strings.Contains(raw, "stack: mixed # custom") {
		t.Fatal("the form dropped a YAML edit")
	}

	save := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	m, _ = update(m, save)
	want := mihomo.TUNSettings{Device: "Vpn2", Stack: "mixed", StrictRoute: new(false), DNSHijack: new([]string{}),
		RouteExcludeAddress: new([]string{"192.0.2.0/24"})}
	if m.network.Step != "review" || m.network.Focus != "ports.back" || !m.network.TUN.Settings.Equal(want) ||
		hasAction(m.targets, network.TUNModeID) || hasAction(m.targets, network.TUNYAMLID) || b.attempts != 0 ||
		!strings.Contains(ansi.Strip(m.screen), "1420 →") || strings.Contains(m.screen, "# custom") {
		t.Fatalf("wrong review or unsafely applied draft\n%s", ansi.Strip(m.screen))
	}
	m, _ = update(m, save, special(tea.KeyEnter))
	if m.network.Focus != network.TUNYAMLID || m.network.TUN.YAML.Value() != raw || b.attempts != 0 {
		t.Fatal("returning from review did not preserve the YAML document")
	}
	m, _ = clickTarget(t, m, "ports.save")
	m, cmd := clickTarget(t, m, "ports.apply")
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.network.Open || b.attempts != 1 || len(b.saved) != 1 || !b.saved[0].Equal(want) || m.snapshot.TUNReview() != original {
		t.Fatal("confirmed parameters or host permission changed unexpectedly")
	}
}

func TestTUNYAMLValidationResetAndStaleDraft(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{Stack: "system"})
	defer m.stopRuntime()
	m, _ = update(m, paste("bad/name"), special(tea.KeyF2))
	if m.network.TUN.YAML != nil || m.network.Focus != "tun.field.device" || m.network.Problem == "" || m.network.Field(m.network.Focus).Value() != "bad/name" {
		t.Fatal("an invalid form was discarded")
	}
	m, _ = clickTarget(t, m, "tun.field.device.clear")
	m, _ = clickTarget(t, m, network.TUNModeID)
	for _, raw := range []string{"tun: [private-value", "tun: {enable: true}", "tun: {include-uid: [1001]}", "tun: {mtu: 1}"} {
		m = replaceTUNYAML(t, m, raw)
		for _, action := range []string{network.TUNModeID, "ports.save"} {
			m, _ = clickTarget(t, m, action)
			if m.network.TUN.YAML.Value() != raw || m.network.Focus != network.TUNYAMLID || !m.ctrlCHasDraft() ||
				m.network.Problem == "" || strings.Contains(m.network.Problem, "private-value") || m.form != "" || b.attempts != 0 {
				t.Fatal("invalid YAML was discarded, disclosed in a diagnostic, or submitted")
			}
		}
	}
	m, _ = clickTarget(t, m, "tun.reset")
	if m.network.TUN.YAML.Value() != "tun: {}\n" || m.network.Problem != "" || !m.network.Changed() || !m.snapshot.TUN || !m.snapshot.Capabilities.TUNAuthorized {
		t.Fatal("YAML reset failed to clear only the draft")
	}
	m, _ = clickTarget(t, m, "ports.save")
	if m.network.Step != "review" || m.network.TUN.Settings != (mihomo.TUNSettings{}) {
		t.Fatal("reset skipped review or wrote explicit defaults")
	}
	m, _ = update(m, special(tea.KeyEscape))
	m = replaceTUNYAML(t, m, "tun: {device: PrivateTun}")
	m.snapshot.Generation = "replacement"
	m, _ = update(m, special(tea.KeyF2))
	if m.network.Step != "load-error" || m.network.TUN.YAML != nil || m.ctrlCHasDraft() ||
		hasAction(m.targets, network.TUNModeID) || strings.Contains(m.screen, "PrivateTun") || b.attempts != 0 {
		t.Fatal("a stale YAML draft was visible or actionable")
	}
}

func TestTUNYAMLRejectAndRetry(t *testing.T) {
	m, b := tunEditorModel(t, mihomo.TUNSettings{})
	defer m.stopRuntime()
	m.closeNetwork()
	m.layout()
	m, _ = clickTarget(t, m, "network.tunDetails")
	m, _ = update(m, special(tea.KeyF2))
	const raw = "tun: {mtu: 1500} # draft\n"
	m = replaceTUNYAML(t, m, raw)
	m, _ = clickTarget(t, m, "ports.save")
	b.saveErr = errors.New("fixture rejected settings")
	m, cmd := clickTarget(t, m, "ports.apply")
	m, _ = update(m, profileJobMessage(t, cmd))
	if m.network.Step != "edit" || m.network.Focus != network.TUNYAMLID || m.network.TUN.YAML.Value() != raw ||
		m.network.Problem == "" || !m.ctrlCHasDraft() || b.attempts != 1 {
		t.Fatal("rejected save lost its source or review state")
	}
	m = replaceTUNYAML(t, m, "tun: {mtu: 1400}")
	m, _ = update(m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.network.Step != "review" || m.network.TUN.Settings.MTU != 1400 || b.attempts != 1 {
		t.Fatal("retry skipped review or retained the rejected settings")
	}
}
