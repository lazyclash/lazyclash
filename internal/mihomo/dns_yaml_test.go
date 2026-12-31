package mihomo

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestDNSYAMLFormKeepsNativeFields(t *testing.T) {
	const source = `# instance preset
dns:
  enable: false
  ipv6: true
  enhanced-mode: fake-ip
  prefer-h3: true # keep this
  fake-ip-range: 198.18.0.1/16
  nameserver: [192.0.2.10]
  default-nameserver: [system, 192.0.2.11]
  proxy-server-nameserver: [192.0.2.12]
  fallback: [192.0.2.13]
  fallback-filter:
    geoip: true
  fake-ip-filter: ['*.lan', '+.lab.example', nas.example]
  nameserver-policy:
    'geosite:cn': 192.0.2.14
    '+.lab.example': [192.0.2.15, 192.0.2.16]
    'rule-set:office': 192.0.2.17
    old.example: 192.0.2.18
  proxy-server-nameserver-policy:
    z.example: 192.0.2.19
    a.example: 192.0.2.20
`
	d, err := (DNSOverride{}).WithYAML(source)
	testutil.NoError(t, err)
	if d.Enabled || !d.DisableDNS || d.IPv6 != "on" || d.EnhancedMode != "fake-ip" || d.Nameservers != "192.0.2.10" ||
		d.Bootstrap != "system\n192.0.2.11" || d.ProxyDNS != "192.0.2.12" {
		t.Fatal("the visual fields do not match the preset")
	}
	routes, err := d.RouteList()
	testutil.NoError(t, err)
	if !slices.Equal(routes, []DNSRoute{
		{Domain: "+.lab.example", Real: true, Servers: "192.0.2.15\n192.0.2.16"},
		{Domain: "old.example", Servers: "192.0.2.18"},
		{Domain: "nas.example", Real: true},
	}) {
		t.Fatal("plain domain projections lost the order or included unsupported selectors")
	}
	text, err := d.YAMLText()
	testutil.NoError(t, err)
	if text != source {
		t.Fatal("viewing the visual form rewrote the original YAML")
	}
	d.DisableDNS, d.Nameservers, d.Bootstrap, d.IPv6 = false, "192.0.2.21\n192.0.2.22", "", ""
	routes[0].Servers = "192.0.2.23"
	testutil.NoError(t, d.SetRoutes([]DNSRoute{routes[0], {Domain: "new.example", Servers: "192.0.2.24"}}))
	d, err = d.Normalize()
	testutil.NoError(t, err)
	if !strings.Contains(d.YAML, "# keep this") || !strings.Contains(d.YAML, "# instance preset") {
		t.Fatal("an unrelated visual field change removed comments")
	}
	raw := []byte(d.YAML)
	checkDNSPolicy(t, raw, "nameserver-policy", "geosite:cn", "+.lab.example", "rule-set:office", "new.example")
	checkDNSPolicy(t, raw, "proxy-server-nameserver-policy", "z.example", "a.example")
	cfg, err := decodeConfig(raw)
	testutil.NoError(t, err)
	fields := cfg["dns"].(map[string]any)
	if fields["ipv6"] != nil || fields["default-nameserver"] != nil || fields["enable"] != true ||
		fields["prefer-h3"] != true || fields["fake-ip-range"] != "198.18.0.1/16" ||
		!reflect.DeepEqual(fields["nameserver"], []any{"192.0.2.21", "192.0.2.22"}) ||
		!reflect.DeepEqual(fields["fake-ip-filter"], []any{"*.lan", "+.lab.example"}) ||
		!reflect.DeepEqual(fields["fallback-filter"], map[string]any{"geoip": true}) {
		t.Fatal("native fields were lost or inherited fields were left pinned")
	}
	again, err := (DNSOverride{}).WithYAML(d.YAML)
	testutil.NoError(t, err)
	if again != d {
		t.Fatal("reopening the synchronized YAML produced a different preset")
	}
}

func TestDNSYAMLBuildAndRelease(t *testing.T) {
	opts := buildOptions(`dns:
  enable: true
  ipv6: true
  prefer-h3: false
  fallback: [192.0.2.1]
  fallback-filter: {geoip: false, geoip-code: CN}
  nameserver-policy:
    'rule-set:lab': 192.0.2.2
    'geosite:cn': 192.0.2.3
    old.example: 192.0.2.4
  fake-ip-filter: ['*.local']
`)
	opts.Overrides = []byte("dns: {prefer-h3: false, listen: ':53'}\n")
	original, err := Build(opts)
	testutil.NoError(t, err)
	d, err := (DNSOverride{}).WithYAML(`dns:
  enable: false
  listen: "0.0.0.0:5353"
  prefer-h3: true
  fallback: [192.0.2.5]
  fallback-filter: {geoip: true}
  nameserver-policy:
    'geosite:cn': 192.0.2.6
    new.example: 192.0.2.7
  fake-ip-filter: ['*.lan']
`)
	testutil.NoError(t, err)
	opts.DNSOverride = d
	inactive, err := Build(opts)
	testutil.NoError(t, err)
	if string(inactive) != string(original) {
		t.Fatal("editing an inactive preset changed the deployed configuration")
	}
	opts.DNSOverride.Enabled = true
	raw, report, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	checkDNSPolicy(t, raw, "nameserver-policy", "rule-set:lab", "geosite:cn", "old.example", "new.example")
	cfg, err := decodeConfig(raw)
	testutil.NoError(t, err)
	dns := cfg["dns"].(map[string]any)
	if dns["enable"] != false || dns["listen"] != "" || dns["ipv6"] != true || dns["prefer-h3"] != true ||
		dns["nameserver-policy"].(dnsPolicy)[1].value != "192.0.2.6" ||
		!reflect.DeepEqual(dns["fallback"], []any{"192.0.2.5"}) ||
		!reflect.DeepEqual(dns["fake-ip-filter"], []any{"*.local", "*.lan"}) ||
		!reflect.DeepEqual(dns["fallback-filter"], map[string]any{"geoip": true, "geoip-code": "CN"}) ||
		report.Ownership["dns.prefer-h3"] != (FieldOwnership{EditSourceOverlay, EditSourceSettings}) {
		t.Fatal("the instance preset failed to honor merged DNS fields or the private listener")
	}
	opts.TUN = true
	if builtConfig(t, opts)["dns"].(map[string]any)["enable"] != true {
		t.Fatal("an explicit DNS preference overrode the TUN requirement")
	}
}

func TestDNSYAMLInterfaceAndFilterMode(t *testing.T) {
	d := DNSOverride{Enabled: true}
	testutil.NoError(t, d.SetRoutes([]DNSRoute{{Domain: "lab.example", Servers: "192.0.2.8", Interface: "wg0"}}))
	source, err := d.YAMLText()
	testutil.NoError(t, err)
	next, err := d.WithYAML(source + "    prefer-h3: true\n")
	testutil.NoError(t, err)
	if next.Routes != d.Routes || !next.Enabled || next.DisableDNS {
		t.Fatal("YAML editing lost the explicitly bound interface")
	}
	const whitelist = "dns: {fake-ip-filter-mode: whitelist, fake-ip-filter: [lab.example]}\n"
	next, err = d.WithYAML(whitelist)
	testutil.NoError(t, err)
	if next.Routes != "" {
		t.Fatal("whitelist matches appeared as real IP exceptions")
	}
	testutil.NoError(t, next.SetRoutes([]DNSRoute{{Domain: "lab.example", Real: true}}))
	if _, err := next.Normalize(); err == nil {
		t.Fatal("an incompatible real IP exception replaced the whitelist")
	}
}

func TestDNSYAMLValidation(t *testing.T) {
	d := DNSOverride{Enabled: true, Nameservers: "192.0.2.10"}
	for _, text := range []string{
		"", "secret: private-value", "dns: []", "dns: {}\nsecret: private-value",
		"dns: {enable: true, enable: false}", "dns: {}\n---\ndns: {}",
		"dns: {enable: private-value}", "dns: {ipv6: null}", "dns: {prefer-h3: 1}",
		"dns: {nameserver: [null]}", "dns: {nameserver: ['bad private-value']}",
		"dns: {nameserver-policy: []}", "dns: {nameserver-policy: {a.example: []}}",
		"dns: {fake-ip-filter: [true]}", "dns: {fallback: !unknown private-value}",
	} {
		got, err := d.WithYAML(text)
		if err == nil || got != d || strings.Contains(err.Error(), "private-value") {
			t.Errorf("invalid document was applied, changed the draft, or leaked data: %v", err)
		}
	}
}
