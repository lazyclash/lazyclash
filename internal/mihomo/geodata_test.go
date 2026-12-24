package mihomo

import (
	"bytes"
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestGeoReloadGuardPreservesIngressAndBlocksOtherTraffic(t *testing.T) {
	source, err := geodata.ServeLocal(t.Context(), nil)
	testutil.NoError(t, err)
	defer source.Close()
	old := []byte(`mode: direct
mixed-port: 7890
allow-lan: true
bind-address: 192.0.2.1
authentication: ["alice:fixture"]
skip-auth-prefixes: ["127.0.0.1/32"]
lan-allowed-ips: ["192.0.2.0/24"]
lan-disallowed-ips: ["192.0.2.3/32"]
tun: {enable: true, device: "lc-fixture", auto-route: false}
profile: {store-fake-ip: true}
dns:
  enable: true
  listen: "127.0.0.1:5400"
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.32.1/20
  fake-ip-range6: "fc00::1/64"
  fake-ip-filter: ["geosite:private"]
  nameserver: ["https://private.invalid/dns"]
rules: ["MATCH,DIRECT"]
geo-auto-update: true
geox-url: {geoip: "https://private.invalid/db"}
proxy-providers: {p: {url: "https://private.invalid/provider"}}
rule-providers: {r: {url: "https://private.invalid/rules"}}
`)
	raw, err := GeoReloadGuard(old, source, map[string]bool{"geosite": true, "geoip": true}, true)
	testutil.NoError(t, err)
	before, err := decodeConfig(old)
	testutil.NoError(t, err)
	guard, err := decodeConfig(raw)
	testutil.NoError(t, err)
	for _, key := range []string{"mixed-port", "allow-lan", "bind-address", "authentication",
		"skip-auth-prefixes", "lan-allowed-ips", "lan-disallowed-ips", "tun"} {
		if !reflect.DeepEqual(guard[key], before[key]) {
			t.Fatalf("changed %s during guard", key)
		}
	}
	if bytes.Contains(raw, []byte("private.invalid")) || guard["mode"] != "rule" || guard["geo-auto-update"] != false ||
		guard["etag-support"] != false || guard["geodata-mode"] != true {
		t.Fatal("guard retained active upstream configuration")
	}
	dns := guard["dns"].(map[string]any)
	if dns["listen"] != "127.0.0.1:5400" || !reflect.DeepEqual(dns["nameserver"], []any{"rcode://refused"}) ||
		dns["fake-ip-filter-mode"] != "rule" || !reflect.DeepEqual(dns["fake-ip-filter"], []any{"MATCH,real-ip"}) {
		t.Fatal("temporary DNS policy can send queries upstream")
	}
	if dns["enhanced-mode"] != "fake-ip" || dns["fake-ip-range"] != "198.18.32.1/20" ||
		dns["fake-ip-range6"] != "fc00::1/64" || !reflect.DeepEqual(guard["profile"], before["profile"]) {
		t.Fatal("guard changed the TUN address or fake-IP pool")
	}
	want := []any{fmt.Sprintf("AND,((IN-TYPE,INNER),(DST-PORT,%d),(IP-CIDR,127.0.0.1/32)),DIRECT", source.Port()),
		"MATCH,REJECT", "GEOSITE,cn,REJECT", "GEOIP,cn,REJECT,no-resolve"}
	if !reflect.DeepEqual(guard["rules"], want) {
		t.Fatal("guard did not restrict new connections to the local updater")
	}
	for kind, url := range source.URLs() {
		if guard["geox-url"].(map[string]any)[kind] != url {
			t.Fatal("guard did not override all download URLs")
		}
	}
}

func TestGeoSourcesRespectPartialOverridesAndCredentials(t *testing.T) {
	defaults, err := GeoSources([]byte("{}"))
	if err != nil || len(defaults) != 4 {
		t.Fatalf("default source identities: %v", err)
	}
	sources := func(raw string) map[string]string {
		t.Helper()
		result, err := GeoSources([]byte(raw))
		testutil.NoError(t, err)
		return result
	}
	if !maps.Equal(defaults, sources("geox-url: {mmdb: "+geodata.DefaultURLs()["mmdb"]+"}")) {
		t.Fatal("explicit default source should be reusable")
	}
	a := sources("geox-url: {geosite: 'https://example.invalid/private?key=a'}")
	b := sources("geox-url: {geosite: 'https://example.invalid/private?key=b'}")
	for kind, original := range defaults {
		if kind == "geosite" {
			if a[kind] == original || a[kind] == b[kind] || len(a[kind]) != 64 {
				t.Fatal("distinct private sources share identity")
			}
		} else if a[kind] != original || b[kind] != original {
			t.Fatalf("unrelated %s source changed", kind)
		}
	}
}
