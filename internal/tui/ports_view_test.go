package tui

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestPortsLayoutPreservesHitPriorityAcrossKeyboardOrdering(t *testing.T) {
	for _, kind := range []string{"lan", "terminal"} {
		p := newPortsState()
		p.kind, p.step = kind, "edit"
		hits := []layout.Region{
			{ID: "field.clear", X: 15, Y: 2, W: 2, H: 1},
			{ID: bindOptionPrefix + "all", X: 1, Y: 3, W: 12, H: 1},
			{ID: "field", X: 1, Y: 2, W: 19, H: 1},
			{ID: layout.TooltipPrefix + "field", X: 2, Y: 1, W: 1, H: 1},
			{ID: "top", Y: 0, W: 8, H: 1},
			{ID: "offscreen", Y: 29, W: 8, H: 1},
		}
		original := slices.Clone(hits)
		doc := wizardDocument{targets: hits, width: 32, lines: make([]string, 30)}
		dialog := p.layoutDialog(doc, []wizardButton{{"ports.cancel", "Cancel"}, {"ports.save", "Save"}}, 14, true)
		want := []string{"top", "field", "field.clear", "offscreen", "ports.cancel", "ports.save"}
		if !slices.Equal(p.controls, want) || !slices.Equal(dialog.doc.targets, original) {
			t.Fatalf("%s keyboard=%v or pointer order changed", kind, p.controls)
		}
		id, click := p.pointer(tea.MouseClickMsg{X: 16, Y: 2, Button: tea.MouseLeft}, dialog.doc.targets)
		if id != "field.clear" || !click {
			t.Fatalf("clear action obscured by enclosing field on %s", kind)
		}
	}
}

func TestPortsLayoutUsesOneTabStopPerDNSChoice(t *testing.T) {
	p := newPortsState()
	p.kind, p.step, p.focus = dnsOverrideID, "edit", modePrefix+"redir-host"
	p.core = &coreDraft{enabled: true}
	p.core.dns.EnhancedMode, p.core.dns.IPv6 = "fake-ip", "off"
	doc := wizardDocument{locale: i18n.New(i18n.English)}
	for _, id := range []string{modePrefix, modePrefix + "fake-ip", p.focus, ipv6Prefix, ipv6Prefix + "off", ipv6Prefix + "on", nameserversID} {
		doc.targets = append(doc.targets, layout.Region{ID: id})
	}
	p.collectControls(doc, nil)
	if !slices.Equal(p.controls, []string{modePrefix + "redir-host", ipv6Prefix + "off", nameserversID}) {
		t.Fatalf("wrong stops %v", p.controls)
	}
	p.moveFocus(false)
	p.collectControls(doc, nil)
	p.moveFocus(true)
	if p.focus != modePrefix+"fake-ip" {
		t.Fatalf("re-entered the group away from the saved choice: %q", p.focus)
	}
}
