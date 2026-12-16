package tui

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func TestPortsInputKeepsLineNavigationInsideAccessPolicy(t *testing.T) {
	p := newPortsState()
	p.kind, p.step, p.focus = "rules", "edit", allowedNetworksID
	p.controls = []string{allowedNetworksID, "ports.cancel", "ports.save"}
	area := newAccessTextarea("192.0.2.0/24", "", 3)
	p.access.areas = map[string]*textarea.Model{allowedNetworksID: area}
	area.Focus()
	locale := i18n.New(i18n.English)
	for _, key := range []rune{tea.KeyEnter, tea.KeyUp, tea.KeyDown} {
		id, _ := p.handleKey(special(key), locale)
		if id != "" || p.focus != allowedNetworksID || area.LineCount() != 2 {
			t.Fatalf("key %d escaped multiline editor or submitted the policy", key)
		}
	}
	before := area.Value()
	p.updateInput(tea.PasteMsg{Content: strings.Repeat("198.51.100.0/24\n", 9999)}, locale)
	if area.Value() != before || p.err != locale.T("access.listTooLong") {
		t.Fatal("oversized paste modified the policy or left no diagnostic")
	}
	p.handleKey(special(tea.KeyTab), locale)
	if p.focus != "ports.cancel" {
		t.Fatalf("Tab did not reach the safe exit, focus %q", p.focus)
	}
}

func TestPortsInputZeroBlurAndReverseFocusInOneEvent(t *testing.T) {
	p := newPortsState()
	p.kind, p.step = "proxy", "edit"
	p.controls = []string{"ports.mixed", "ports.mixed.clear", "ports.http", "ports.cancel", "ports.save"}
	p.mixed.SetValue("000")
	p.moveFocus(true)
	if p.focus != "ports.save" || p.mixed.Value() != "" || slices.Contains(p.controls, "ports.mixed.clear") {
		t.Fatal("reverse traversal retained the clear button for a disabled listener")
	}
	p.moveFocus(false)
	p.moveFocus(false)
	if p.focus != "ports.http" {
		t.Fatalf("focus stopped on a removed control: %q", p.focus)
	}
}

func TestPortsInputRepeatedEnterCannotSubmitDraftOrReview(t *testing.T) {
	locale := i18n.New(i18n.English)
	p := newPortsState()
	p.kind = "proxy"
	for _, item := range []struct{ step, focus, submit string }{
		{"edit", "ports.mixed", "ports.save"},
		{"review", "ports.apply", "ports.apply"},
	} {
		p.step, p.focus = item.step, item.focus
		id, cmd := p.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}, locale)
		if id != "" || cmd != nil {
			t.Fatalf("%s: repeated enter returned %q", item.step, id)
		}
		id, _ = p.handleKey(special(tea.KeyEnter), locale)
		if id != item.submit {
			t.Fatalf("%s: enter returned %q, want %q", item.step, id, item.submit)
		}
	}
}

func TestPortsPointerUsesScreenOrderAndConsumesMenuDismissal(t *testing.T) {
	p := newPortsState()
	p.controls = []string{"ports.cancel", "ports.save"}
	targets := []layout.Region{
		{ID: layout.TooltipPrefix + "note", X: 1, Y: 1, W: 1, H: 1},
		{ID: "ports.save", X: 1, Y: 1, W: 4, H: 1},
		{ID: "ports.cancel", X: 1, Y: 1, W: 6, H: 1},
	}
	for _, tc := range []struct {
		x        int
		hover    string
		activate bool
	}{
		{1, layout.TooltipPrefix + "note", false},
		{2, "ports.save", true},
		{5, "ports.cancel", true},
		{7, "", false},
	} {
		id, activate := p.pointer(tea.MouseClickMsg{X: tc.x, Y: 1, Button: tea.MouseLeft}, targets)
		if id != tc.hover || activate != tc.activate {
			t.Fatalf("x=%d returned (%q,%t), want (%q,%t)", tc.x, id, activate, tc.hover, tc.activate)
		}
	}
	menu := &p.access.bindMenu
	menu.open, menu.bounds = true, layout.Region{X: 1, Y: 2, W: 6, H: 1}
	id, activate := p.pointer(tea.MouseClickMsg{X: 2, Y: 1, Button: tea.MouseLeft}, targets)
	if menu.open || !p.reveal || id != "" || activate {
		t.Fatal("click outside the menu reached the save button")
	}
}
