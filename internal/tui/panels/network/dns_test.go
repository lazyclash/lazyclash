package network

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
)

func TestDNSRouteEditor(t *testing.T) {
	l := i18n.New(i18n.English)
	p := NewCoreEditor(DNSOverrideID, app.Snapshot{}, l)
	m := Editor{Panel: &p, Locale: l, Height: 24, DNSInterfaces: func(int) []string { return []string{"wg0"} }}
	action := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			if ok, _ := m.ActivateCoreField(id); !ok {
				t.Fatal(id)
			}
		}
	}
	action(CoreEnabledID, routesID, addID)
	if _, ok := m.CoreProposal(); ok {
		t.Fatal("nested editor must not save")
	}
	if len(m.DNSActions()) != 2 || m.DNSActions()[1].ID != doneID {
		t.Fatal(m.DNSActions())
	}
	p.Field(nameID).Focus()
	p.UpdateInput(tea.PasteMsg{Content: "+.lab.example"}, l)
	if !p.Core.suffix || p.Field(nameID).Value() != "lab.example" {
		t.Fatal("pasted scope was not transferred to the choice")
	}
	action(pickID, optionPrefix+"1", doneID)
	if p.Focus != serversID || p.Problem == "" {
		t.Fatal(p.Focus, p.Problem)
	}
	p.Textarea(serversID).SetValue("https://dns.example/private#DIRECT")
	action(doneID)
	if p.Focus != interfaceID || p.Problem == "" || strings.Contains(p.Problem, "private") {
		t.Fatal(p.Focus, p.Problem)
	}
	p.Textarea(serversID).SetValue("https://dns.example/private")
	action(doneID)
	want := mihomo.DNSRoute{Domain: "+.lab.example", Real: true, Servers: "https://dns.example/private", Interface: "wg0"}
	if !slices.Equal(p.Core.rules, []mihomo.DNSRoute{want}) || p.Focus != rowPrefix+"0" {
		t.Fatal(p.Focus, p.Core.rules, p.Problem)
	}
	action(p.Focus, exactID, realID)
	if p.Core.page != "dns.edit" || p.dnsKey("d") != "" {
		t.Fatal("Enter should edit without list shortcuts")
	}
	p.Field(nameID).SetValue("discard.example")
	action(cancelID)
	if p.Core.rules[0] != want {
		t.Fatal("cancel mutated draft")
	}
	action(addID)
	p.Field(nameID).SetValue("+.LAB.EXAMPLE")
	action(doneID)
	if p.Focus != nameID || p.Problem == "" {
		t.Fatal("duplicate not focused")
	}
	action(cancelID)
	for _, w := range []int{30, 60} {
		d := modal.Document{Width: w, Locale: l}
		m.CoreFields(&d)
		for _, line := range d.Lines {
			if ansi.StringWidth(line) > w || strings.Contains(line, "private") {
				t.Fatalf("unsafe row %q", line)
			}
		}
		found := false
		for _, hit := range d.Targets {
			if hit.ID == rowPrefix+"0" {
				line := d.Lines[hit.Y]
				found = hit.H == 1 && strings.Contains(line, "wg0") && strings.Contains(line, "DoH") && strings.Contains(line, "+.")
			}
		}
		if !found {
			t.Fatal(d.Lines)
		}
	}
	if !p.SelectDNSRule(rowPrefix+"0") || p.Core.page != "" || p.dnsKey("a") != addID {
		t.Fatal("selection changed page")
	}
	action(p.dnsKey("m"))
	if name, ok := p.DNSRouteQuery(routeQueryID); !ok || name != want.Domain {
		t.Fatal(name, ok)
	}
	action(removeID)
	if p.Focus != cancelID {
		t.Fatal("destructive default")
	}
	action(cancelID)
	if len(p.Core.rules) != 1 || p.Core.page != "dns.menu" {
		t.Fatal("cancel deleted rule")
	}
	action(cancelID)
	action(p.dnsKey("d"))
	if p.Focus != cancelID {
		t.Fatal("destructive shortcut")
	}
	action(confirmID)
	edit, ok := m.CoreProposal()
	if !ok || edit.DNS.Routes != "" || p.Focus != addID {
		t.Fatal("last rule retained")
	}
}

func TestDNSUnfinishedRuleTracksOnlyActiveEdits(t *testing.T) {
	l := i18n.New(i18n.English)
	s := app.Snapshot{DNSOverride: mihomo.DNSOverride{Enabled: true}}
	if err := s.DNSOverride.SetRoutes([]mihomo.DNSRoute{{Domain: "+.lab.example", Real: true, Servers: "192.0.2.1", Interface: "wg0"}}); err != nil {
		t.Fatal(err)
	}
	p := NewCoreEditor(DNSOverrideID, s, l)
	m := Editor{Panel: &p, Locale: l, DNSInterfaces: func(int) []string { return []string{"wg0"} }}
	check := func(want bool, ids ...string) {
		t.Helper()
		for _, id := range ids {
			if ok, _ := m.ActivateCoreField(id); !ok {
				t.Fatal(id)
			}
		}
		if p.Changed() != want {
			t.Fatalf("page %q, focus %q: want changed=%t", p.Core.page, p.Focus, want)
		}
	}
	check(false, routesID, rowPrefix+"0")
	check(true, exactID)
	check(false, suffixID)
	check(true, realID, pickID)
	check(false, cancelID, realID)
	p.Field(interfaceID).SetValue("")
	check(true)
	check(false, cancelID)
	check(false, menuID, editID)
	p.Textarea(serversID).SetValue("unfinished")
	check(true)
	check(false, cancelID)
	check(false, cancelID, addID)
	check(true, suffixID)
	check(false, cancelID)
}

func TestDNSOptionsKeepYAMLSpellingsAndSeparateInheritance(t *testing.T) {
	for _, lang := range []string{i18n.Chinese, i18n.English} {
		locale := i18n.New(lang)
		p := NewCoreEditor(DNSOverrideID, app.Snapshot{}, locale)
		for prefix, values := range map[string][]string{
			ModePrefix: {"fake-ip", "redir-host"},
			IPv6Prefix: {"true", "false"},
		} {
			items := p.dnsChoices(prefix, locale).Items
			if len(items) != 3 || items[0].Label != locale.T("dns.inherit") ||
				items[1].Label != values[0] || items[2].Label != values[1] {
				t.Errorf("%s/%s: unexpected options %+v", lang, prefix, items)
			}
		}
	}
}

func TestDNSOverrideTabsOnlyShowDraft(t *testing.T) {
	const oldID = "ports.dnsApplied"
	for _, lang := range []string{i18n.English, i18n.Chinese} {
		l := i18n.New(lang)
		for _, enabled := range []bool{false, true} {
			s := app.Snapshot{
				DNSOverride: mihomo.DNSOverride{Enabled: enabled, Nameservers: "https://dns.example/private"},
				DNSPolicies: []mihomo.DNSPolicySummary{{Domain: "lab.example", Real: true}},
				DNSSources:  map[string]string{"nameserver": "global"},
			}
			p := NewCoreEditor(DNSOverrideID, s, l)
			m := Editor{Panel: &p, Locale: l, Height: 24}
			for _, tab := range dnsTabs {
				m.ActivateCoreField(tab)
				if p.Core.tab != tab || p.Core.page != "" || m.DNSActions() != nil || p.Access.Areas[NameserversID].Value() != s.DNSOverride.Nameservers {
					t.Fatalf("%s: unexpected page or lost draft", tab)
				}
				for _, width := range []int{30, 60} {
					d := modal.Document{Width: width, Locale: l}
					m.CoreFields(&d)
					text := ansi.Strip(strings.Join(d.Lines, ""))
					if strings.Contains(text, "lab.example") || (!enabled && strings.Contains(text, "private")) || strings.Contains(text, "查看已应用配置") || strings.Contains(text, "View applied settings") {
						t.Fatal(tab, text)
					}
					if !enabled && tab == basicID && !strings.Contains(text, l.T("dns.serverCount", 1)) {
						t.Fatal("missing saved DNS count", text)
					}
					for _, hit := range d.Targets {
						if hit.ID == oldID {
							t.Fatal(tab, hit)
						}
					}
					p.LayoutDialog(d, nil, 22, false)
					if slices.Contains(p.Controls, oldID) || p.Focus == oldID {
						t.Fatal(tab, p.Controls)
					}
				}
			}
		}
	}
}

func TestDisabledDNSUsesSavedSummariesWithoutControls(t *testing.T) {
	l := i18n.New(i18n.English)
	saved := mihomo.DNSOverride{ProxyDNS: "https://private.example/dns-query?token=secret"}
	if err := saved.SetRoutes([]mihomo.DNSRoute{{Domain: "lab.example", Servers: saved.ProxyDNS}}); err != nil {
		t.Fatal(err)
	}
	p := NewCoreEditor(DNSOverrideID, app.Snapshot{DNSOverride: saved}, l)
	m := Editor{Panel: &p, Locale: l, Height: 24}
	p.Core.rules[0].Domain = "draft.example"
	p.Access.Areas[bootstrapID].SetValue("invalid-draft")
	for _, tab := range []string{routesID, advancedID} {
		m.ActivateCoreField(tab)
		d := modal.Document{Width: 35, Locale: l}
		m.CoreFields(&d)
		text := ansi.Strip(strings.Join(d.Lines, "\n"))
		for _, hidden := range []string{"private.example", "secret", "draft"} {
			if strings.Contains(text, hidden) {
				t.Fatal(text)
			}
		}
		for _, hit := range d.Targets {
			if !slices.Contains(dnsTabs, hit.ID) {
				t.Fatal("interactive disabled control", hit.ID)
			}
		}
		if tab == routesID && (!strings.Contains(text, "lab.example") || !strings.Contains(text, "DoH")) {
			t.Fatal(text)
		}
		if tab == advancedID && (!strings.Contains(text, l.T("dns.inherit")) || !strings.Contains(text, l.T("dns.serverCount", 1))) {
			t.Fatal(text)
		}
	}
	m.ActivateCoreField(basicID)
	m.ActivateCoreField(CoreEnabledID)
	if !p.Core.Enabled || p.Core.rules[0].Domain != "draft.example" || p.Access.Areas[bootstrapID].Value() != "invalid-draft" {
		t.Fatal("lost unsaved DNS edits")
	}
}

func TestDNSInvalidAdvancedDraftRevealsField(t *testing.T) {
	l := i18n.New(i18n.English)
	p := NewCoreEditor(DNSOverrideID, app.Snapshot{}, l)
	m := Editor{Panel: &p, Locale: l}
	m.ActivateCoreField(CoreEnabledID)
	p.Textarea(proxyDNSID).SetValue("bad address")
	if _, ok := m.CoreProposal(); ok || p.Core.tab != advancedID || p.Focus != proxyDNSID || !p.Reveal || p.Problem == "" {
		t.Fatal(p.Focus, p.Problem)
	}
}
