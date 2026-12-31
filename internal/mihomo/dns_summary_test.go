package mihomo

import (
	"reflect"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestDNSServerSummary(t *testing.T) {
	for raw, want := range map[string]string{
		"": "", "192.0.2.1": "192.0.2.1", "2001:db8::1": "2001:db8::1", "fe80::1%private": "×1", "192.0.2.1:53": "×1", "192.0.2.1#private": "×1", "https://user:pass@private/path?q=token#route": "DoH", "tls://private": "DoT", "quic://private": "DoQ", "private://example": "×1", "private\n192.0.2.1": "×2", "192.0.2.1\x1b": "×1",
	} {
		if got := DNSServerSummary(raw); got != want {
			t.Errorf("summary = %q, want %q", got, want)
		}
	}
}

func TestAppliedDNSServerSummary(t *testing.T) {
	rows := appliedDNSPolicies(configDocument{"dns": map[string]any{"nameserver-policy": dnsPolicy{
		{key: "one.example", value: []any{"https://user:pass@private/path?q=token#route"}},
		{key: "two.example", value: "192.0.2.2"},
		{key: "three.example", value: []any{"private", "private"}},
	}}})
	if len(rows) != 3 || rows[0].ServerSummary != "DoH" || rows[1].ServerSummary != "192.0.2.2" || rows[2].ServerSummary != "" || rows[2].ServerCount != 2 {
		t.Fatal(rows)
	}
}

func TestDNSRouteMixedCasePartialActions(t *testing.T) {
	o := buildOptions(`shared: &shared
  Host.Example: 192.0.2.1
  '+.Office.Example': 192.0.2.2
dns:
  nameserver-policy:
    <<: *shared
    office.example: 192.0.2.3
    '+.OFFICE.EXAMPLE': 192.0.2.4
  proxy-server-nameserver-policy: *shared
  fake-ip-filter: [Host.Example, 123, null, Lan.Example]
`)
	o.DNSOverride.Enabled = true
	testutil.NoError(t, o.DNSOverride.SetRoutes([]DNSRoute{
		{Domain: "host.example", Servers: "192.0.2.53"},
		{Domain: "+.office.example", Real: true},
		{Domain: "lan.example", Real: true},
	}))
	raw, report, err := BuildWithReport(o)
	testutil.NoError(t, err)
	checkDNSPolicy(t, raw, "nameserver-policy", "host.example", "+.Office.Example", "office.example", "+.OFFICE.EXAMPLE")
	checkDNSPolicy(t, raw, "proxy-server-nameserver-policy", "Host.Example", "+.Office.Example")
	applied, err := ReadAppliedConfig(raw, "", GeneralSettings{})
	testutil.NoError(t, err)
	report.DNSOrigins.Describe(applied.DNSPolicies, false)
	want := []DNSPolicySummary{
		{Domain: "host.example", ServerSource: "instance", ServerCount: 1, ServerSummary: "192.0.2.53", Real: true, RealSource: "subscription"},
		{Domain: "+.Office.Example", ServerSource: "subscription", ServerCount: 1, ServerSummary: "192.0.2.2", Real: true, RealSource: "instance"},
		{Domain: "office.example", ServerSource: "subscription", ServerCount: 1, ServerSummary: "192.0.2.3"},
		{Domain: "+.OFFICE.EXAMPLE", ServerSource: "subscription", ServerCount: 1, ServerSummary: "192.0.2.4", Real: true, RealSource: "instance"},
		{Domain: "lan.example", Real: true, RealSource: "subscription"},
	}
	if !reflect.DeepEqual(applied.DNSPolicies, want) {
		t.Fatalf("DNS policy summary splits actions for the same domain: %+v", applied.DNSPolicies)
	}
}

func TestDNSOriginsFollowInstanceTUNPolicy(t *testing.T) {
	for _, tc := range []struct {
		settings TUNSettings
		source   string
	}{
		{TUNSettings{}, "instance"},
		{TUNSettings{DNSMode: "disabled", DNSHijack: new([]string{})}, "subscription"},
		{TUNSettings{DNSMode: "native", DNSHijack: new([]string{})}, "instance"},
		{TUNSettings{DNSMode: "disabled"}, "instance"},
	} {
		opts := buildOptions("tun: {dns-mode: disabled, dns-hijack: []}\ndns: {enable: false}\n")
		opts.TUNSettings = tc.settings
		opts.TUN = true
		_, view, err := BuildWithReport(opts)
		if err != nil {
			t.Fatal(err)
		}
		fields := view.DNSOrigins.Fields
		if fields["enable"] != tc.source || fields["nameserver"] != "" || fields["default-nameserver"] != "" {
			t.Errorf("DNS origins for %v: %v", tc.settings, fields)
		}
	}
}
