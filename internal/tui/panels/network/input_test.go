package network

import (
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

func TestTUNLongListsRemainEditableWithoutYAML(t *testing.T) {
	p := New()
	p.Kind = "tun"
	p.InitTUN(app.TUNEditor{})
	p.Focus = tunFieldPrefix + "dns-hijack"
	area := p.Textarea(p.Focus)
	area.Focus()
	locale := i18n.New(i18n.English)
	p.UpdateInput(tea.PasteMsg{Content: strings.Repeat("any:53\n", textareaLineLimit)}, locale)
	if area.Value() != "any:53" || p.Problem != locale.T("tun.settings.listLimit", textareaLineLimit) {
		t.Fatal("large paste changed the draft or suggested editing YAML")
	}
	items := strings.Split(strings.Repeat("any:53,", textareaLineLimit)+"tcp://any:53", ",")
	text := tunListText(items)
	parsed, err := (mihomo.TUNSettings{}).With("dns-hijack", text)
	if err != nil || strings.Count(text, "\n") >= textareaLineLimit || !slices.Equal(*parsed.DNSHijack, items) {
		t.Fatal("reopening a comma-separated list would truncate it")
	}
}

func TestPortsInputKeepsLineNavigationInsideAccessPolicy(t *testing.T) {
	p := New()
	p.Kind, p.Step, p.Focus = "rules", "edit", AllowedNetworksID
	p.Controls = []string{AllowedNetworksID, "ports.cancel", "ports.save"}
	area := widget.NewTextarea("192.0.2.0/24", "", 3)
	p.Access.Areas = map[string]*textarea.Model{AllowedNetworksID: area}
	area.Focus()
	locale := i18n.New(i18n.English)
	for _, key := range []rune{tea.KeyEnter, tea.KeyUp, tea.KeyDown} {
		id, _ := p.HandleKey(tea.KeyPressMsg{Code: key}, locale)
		if id != "" || p.Focus != AllowedNetworksID || area.LineCount() != 2 {
			t.Fatalf("key %d escaped multiline editor or submitted the policy", key)
		}
	}
	before := area.Value()
	p.UpdateInput(tea.PasteMsg{Content: strings.Repeat("198.51.100.0/24\n", 9999)}, locale)
	if area.Value() != before || p.Problem != locale.T("access.listTooLong") {
		t.Fatal("oversized paste modified the policy or left no diagnostic")
	}
	p.HandleKey(tea.KeyPressMsg{Code: tea.KeyTab}, locale)
	if p.Focus != "ports.cancel" {
		t.Fatalf("Tab did not reach the safe exit, focus %q", p.Focus)
	}
}

func TestPortsInputReverseFocusKeepsInvalidDraft(t *testing.T) {
	p := New()
	p.Kind, p.Step = "proxy", "edit"
	p.Controls = []string{"ports.mixed", "ports.mixed.random", "ports.mixed.toggle", "ports.http.toggle", "ports.cancel"}
	p.Mixed.SetValue("000")
	p.moveFocus(true)
	if p.Focus != "ports.cancel" || p.Mixed.Value() != "000" {
		t.Fatal("reverse traversal changed an invalid input or missed the safe exit")
	}
	p.moveFocus(false)
	p.moveFocus(false)
	if p.Focus != "ports.mixed.random" {
		t.Fatalf("focus skipped the random control: %q", p.Focus)
	}
}

func TestRandomPortResultBelongsToOneEdit(t *testing.T) {
	p := New()
	p.Open, p.Kind, p.Step = true, "proxy", "edit"
	p.Current = app.RuntimeSettings{MixedPort: 7897, ControllerPort: 9097}
	m := Editor{Panel: &p, Locale: i18n.New(i18n.English)}
	m.InitAccess()
	animate := func(string, bool) {}
	pick := func() RandomPortResult {
		t.Helper()
		handled, cmd := m.PortAction(t.Context(), "ports.mixed.random", animate)
		if !handled || cmd == nil {
			t.Fatal("enabled port did not start a picker")
		}
		return cmd().(RandomPortResult)
	}
	if _, cmd := m.PortAction(t.Context(), "ports.http.random", animate); cmd != nil || p.Changed() {
		t.Fatal("inactive listener started a picker")
	}
	old, latest := pick(), pick()
	m.AcceptRandomPort(old)
	if p.Changed() || p.Access.randomPort != latest.request {
		t.Fatal("a stale result replaced a newer request")
	}
	m.AcceptRandomPort(latest)
	next, valid := m.PortProposal()
	if !valid || next.MixedPort != int(latest.port) || next.MixedPort == 7897 || p.Focus != "ports.mixed.random" {
		t.Fatal("picking a port did not just update the input", latest.err)
	}
	stale := pick()
	if _, valid := m.PortProposal(); valid {
		t.Fatal("old number was still submittable while choosing a new one")
	}
	p.Focus = "ports.mixed"
	p.Mixed.Focus()
	p.Mixed.SetValue("")
	p.UpdateInput(tea.PasteMsg{Content: "12345"}, m.Locale)
	m.AcceptRandomPort(stale)
	if p.Mixed.Value() != "12345" {
		t.Fatal("a late result overwrote typed text")
	}
	stale = pick()
	m.PortAction(t.Context(), "ports.mixed.toggle", animate)
	m.AcceptRandomPort(stale)
	next, valid = m.PortProposal()
	if !valid || next.MixedPort != 0 || next.PausedPorts.Mixed != 12345 {
		t.Fatal("a late result overwrote the number on a disabled row")
	}
	m.PortAction(t.Context(), "ports.mixed.toggle", animate)
	stale = pick()
	m.InitAccess()
	m.AcceptRandomPort(stale)
	if p.Changed() {
		t.Fatal("a reopened editor adopted an old result")
	}
}

func TestPortsInputRepeatedEnterCannotSubmitDraftOrReview(t *testing.T) {
	locale := i18n.New(i18n.English)
	p := New()
	p.Kind = "proxy"
	for _, item := range []struct{ step, focus, submit string }{
		{"edit", "ports.mixed", "ports.save"},
		{"review", "ports.apply", "ports.apply"},
	} {
		p.Step, p.Focus = item.step, item.focus
		id, cmd := p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true}, locale)
		if id != "" || cmd != nil {
			t.Fatalf("%s: repeated enter returned %q", item.step, id)
		}
		id, _ = p.HandleKey(tea.KeyPressMsg{Code: tea.KeyEnter}, locale)
		if id != item.submit {
			t.Fatalf("%s: enter returned %q, want %q", item.step, id, item.submit)
		}
	}
}

func TestPortsPointerUsesScreenOrderAndConsumesMenuDismissal(t *testing.T) {
	p := New()
	p.Controls = []string{"ports.cancel", "ports.save"}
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
		id, activate := p.Pointer(tea.MouseClickMsg{X: tc.x, Y: 1, Button: tea.MouseLeft}, targets)
		if id != tc.hover || activate != tc.activate {
			t.Fatalf("x=%d returned (%q,%t), want (%q,%t)", tc.x, id, activate, tc.hover, tc.activate)
		}
	}
	menu := &p.Access.BindMenu
	menu.Open, menu.Bounds = true, layout.Region{X: 1, Y: 2, W: 6, H: 1}
	id, activate := p.Pointer(tea.MouseClickMsg{X: 2, Y: 1, Button: tea.MouseLeft}, targets)
	if menu.Open || !p.Reveal || id != "" || activate {
		t.Fatal("click outside the menu reached the save button")
	}
}
