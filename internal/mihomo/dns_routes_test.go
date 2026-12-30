package mihomo

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestDNSRouteFieldErrors(t *testing.T) {
	list := []DNSRoute{{Domain: "a", Real: true}, {Domain: "+.a", Real: true}}
	if err := ValidateDNSRoute(DNSRoute{Domain: " A ", Real: true}, list, 0); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		r             DNSRoute
		field, reason string
		line          int
	}{
		{DNSRoute{Domain: " A ", Real: true}, "domain", "duplicate", 0},
		{DNSRoute{Domain: "bad..name", Real: true}, "domain", "domain", 0},
		{DNSRoute{Domain: "b"}, "servers", "emptyAction", 0},
		{DNSRoute{Domain: "b", Interface: "eth0", Real: true}, "servers", "interfaceNeedsServer", 0},
		{DNSRoute{Domain: "b", Interface: "bad#"}, "interface", "interface", 0},
		{DNSRoute{Domain: "b", Interface: "eth0", Servers: "1.1.1.1\n\nhttps://example.test/private#proxy"}, "interface", "interfaceConflict", 3},
		{DNSRoute{Domain: "b", Servers: "\nprivate bad"}, "servers", "server", 2},
	} {
		err := ValidateDNSRoute(tc.r, list, -1)
		var e *DNSFieldError
		if !errors.As(err, &e) || e.Rule != 3 || e.Field != tc.field || e.Line != tc.line || e.Reason != tc.reason || strings.Contains(err.Error(), "private") {
			t.Fatalf("%s: %+v", tc.reason, e)
		}
	}
	_, err := (DNSOverride{Bootstrap: "\nprivate bad"}).Normalize()
	var e *DNSFieldError
	if !errors.As(err, &e) || e.Field != "default-nameserver" || e.Line != 2 {
		t.Fatal(err)
	}
}

func TestDNSRouteValidatesBeforeLowercasing(t *testing.T) {
	var d DNSOverride
	if err := d.SetRoutes([]DNSRoute{{Domain: " Host.Example ", Real: true}, {Domain: "+.XN--BCHER-KVA.Example", Real: true}}); err != nil {
		t.Fatal(err)
	}
	list, err := d.RouteList()
	if err != nil || len(list) != 2 || list[0].Domain != "host.example" || list[1].Domain != "+.xn--bcher-kva.example" {
		t.Fatal(list, err)
	}
	for _, domain := range []string{"İ.example", "+.K.example", "bücher.example", "host.example."} {
		rule := DNSRoute{Domain: domain, Real: true, Servers: "192.0.2.53"}
		var issue *DNSFieldError
		err := ValidateDNSRoute(rule, list, -1)
		if !errors.As(err, &issue) || issue.Field != "domain" || issue.Reason != "domain" || issue.Rule != 3 {
			t.Errorf("unexpected validation result for %q: %v", domain, err)
		}
		before := d
		if err := d.SetRoutes([]DNSRoute{rule}); err == nil || d != before {
			t.Errorf("invalid domain %q changed saved routes", domain)
		}
	}
}

func TestDNSRoutesMerge(t *testing.T) {
	o := buildOptions(`dns:
  fake-ip-filter: ['+.old', '+.lan']
  nameserver-policy: {z: 192.0.2.1, '+.lan': 192.0.2.2, a: 192.0.2.3}
`)
	d := DNSOverride{Enabled: true, Bootstrap: "192.0.2.8", ProxyDNS: "192.0.2.9"}
	if err := d.SetRoutes([]DNSRoute{{Domain: "+.LAN", Real: true, Servers: "192.0.2.53\n192.0.2.54", Interface: "wg0"}, {Domain: "host.example", Real: true}, {Domain: "proxy.example", Servers: "192.0.2.6"}}); err != nil {
		t.Fatal(err)
	}
	o.DNSOverride = d
	raw, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	checkDNSPolicy(t, raw, "nameserver-policy", "z", "+.lan", "a", "proxy.example")
	for _, want := range []string{"192.0.2.53#wg0", "192.0.2.54#wg0", "+.old", "host.example", "192.0.2.8", "192.0.2.9"} {
		if !strings.Contains(string(raw), want) {
			t.Fatal(want)
		}
	}
	if strings.Count(string(raw), "+.lan") != 2 {
		t.Fatal("duplicated filter")
	}
	o.GlobalOverride = []byte("dns: {fake-ip-filter-mode: whitelist}")
	if _, err := Build(o); err == nil {
		t.Fatal("unsafe filter mode")
	}
	o.DNSOverride.Enabled = false
	if raw, err = Build(o); err != nil || strings.Contains(string(raw), "#wg0") {
		t.Fatal("failed to restore", err)
	}
}

func TestDNSRouteReplacesInheritedCaseVariants(t *testing.T) {
	o := buildOptions(`dns:
  nameserver-policy:
    first.example: 192.0.2.1
    '+.OFFICE.Example': 192.0.2.2
    office.example: 192.0.2.3
    Host.Example: 192.0.2.4
    '+.office.EXAMPLE': 192.0.2.5
  fake-ip-filter: [first.example, '+.OFFICE.Example', office.example, Host.Example]
`)
	before, err := Build(o)
	testutil.NoError(t, err)
	o.DNSOverride.Enabled = true
	testutil.NoError(t, o.DNSOverride.SetRoutes([]DNSRoute{
		{Domain: "new.example", Servers: "192.0.2.51", Real: true},
		{Domain: "HOST.example", Servers: "192.0.2.52", Real: true},
		{Domain: "+.Office.example", Servers: "192.0.2.53", Real: true},
		{Domain: "last.example", Servers: "192.0.2.54", Real: true},
	}))
	raw, report, err := BuildWithReport(o)
	testutil.NoError(t, err)
	checkDNSPolicy(t, raw, "nameserver-policy", "first.example", "+.office.example", "office.example", "host.example", "new.example", "last.example")
	cfg, err := decodeConfig(raw)
	testutil.NoError(t, err)
	filters := cfg["dns"].(map[string]any)["fake-ip-filter"]
	want := []any{"first.example", "+.office.example", "office.example", "host.example", "new.example", "last.example"}
	if !reflect.DeepEqual(filters, want) {
		t.Fatalf("filters = %v, want %v", filters, want)
	}
	rows := appliedDNSPolicies(cfg)
	report.DNSOrigins.Describe(rows, false)
	if len(rows) != len(want) || rows[1].ServerSource != "instance" || rows[1].ServerSummary != "192.0.2.53" ||
		rows[2].ServerSource != "subscription" || rows[2].ServerSummary != "192.0.2.3" || rows[3].ServerSummary != "192.0.2.52" {
		t.Fatalf("wrong source or resolver: %+v", rows)
	}
	o.DNSOverride.Enabled = false
	off, err := Build(o)
	testutil.NoError(t, err)
	o.DNSOverride.Enabled = true
	on, err := Build(o)
	testutil.NoError(t, err)
	if !bytes.Equal(off, before) || !bytes.Equal(on, raw) {
		t.Fatal("toggling the override changed the inherited or instance policies")
	}
}

func TestDNSRoutePreservesUnrelatedKeys(t *testing.T) {
	keys := []any{"Other.example", "other.example", "+.I.example", "İ.example", "I.example.", "*.EXAMPLE", "*.example",
		"rule-set:Office", "rule-set:office", "geosite:US", "geosite:us", "regexp:^A", "regexp:^a", "ext:A", "ext:a", 123}
	var policy dnsPolicy
	for _, key := range keys {
		policy = append(policy, dnsPolicyEntry{key, "192.0.2.1"})
	}
	dns := map[string]any{"nameserver-policy": policy, "fake-ip-filter": keys}
	d := DNSOverride{Enabled: true}
	testutil.NoError(t, d.SetRoutes([]DNSRoute{{Domain: "i.example", Real: true, Servers: "192.0.2.53"}}))
	fields, err := d.fields()
	testutil.NoError(t, err)
	wantPolicy := append(slices.Clone(policy), dnsPolicyEntry{"i.example", []any{"192.0.2.53"}})
	wantFilters := append(slices.Clone(keys), "i.example")
	testutil.NoError(t, (configDocument{"dns": dns}).applyDNSOverride(fields))
	if !reflect.DeepEqual(dns["nameserver-policy"], wantPolicy) || !reflect.DeepEqual(dns["fake-ip-filter"], wantFilters) {
		t.Fatal("an unrelated inherited policy or filter was modified")
	}
}

func TestDNSRoutesRejectInvalid(t *testing.T) {
	var d DNSOverride
	for _, list := range [][]DNSRoute{{{Domain: "a", Real: true}, {Domain: "A", Real: true}}, {{Domain: "invalid..name", Real: true}}, {{Domain: "a", Servers: "192.0.2.1#x", Interface: "wg0"}}, {{Domain: "a", Interface: "wg0", Real: true}}, {{Domain: "a", Servers: "192.0.2.1", Interface: "bad&x"}}} {
		if d.SetRoutes(list) == nil {
			t.Fatal(list)
		}
	}
}
