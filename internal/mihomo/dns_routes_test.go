package mihomo

import (
	"errors"
	"strings"
	"testing"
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

func TestDNSRoutesRejectInvalid(t *testing.T) {
	var d DNSOverride
	for _, list := range [][]DNSRoute{{{Domain: "a", Real: true}, {Domain: "A", Real: true}}, {{Domain: "invalid..name", Real: true}}, {{Domain: "a", Servers: "192.0.2.1#x", Interface: "wg0"}}, {{Domain: "a", Interface: "wg0", Real: true}}, {{Domain: "a", Servers: "192.0.2.1", Interface: "bad&x"}}} {
		if d.SetRoutes(list) == nil {
			t.Fatal(list)
		}
	}
}
