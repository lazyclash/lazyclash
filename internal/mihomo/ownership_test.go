package mihomo

import (
	"bytes"
	"reflect"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestBuildOwnershipFollowsTUNWithoutChangingDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, base, global, local string
		input                     EditSource
		wantDNS                   any
	}{
		{"absent", "mode: rule", "", "", "", false},
		{"source", "dns: {enable: false}", "", "", EditSourceBase, false},
		{"global", "dns: {enable: false}", "dns: {enable: true}", "dns: {ipv6: false}", EditSourceGlobalOverlay, true},
		{"profile", "mode: rule", "dns: {enable: true}", "dns: {enable: false}", EditSourceOverlay, false},
		{"explicit null", "mode: rule", "", "dns: {enable: null}", EditSourceOverlay, nil},
		{"cleared parent", "mode: rule", "dns: {enable: true, listen: ''}", "dns: null", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(tc.base)
			opts.GlobalOverride, opts.Overrides = []byte(tc.global), []byte(tc.local)

			opts.General = DefaultGeneralSettings()
			opts.General.IPv6 = "off"
			for _, tun := range []bool{false, true, false} {
				opts.TUN = tun
				raw, report, err := BuildWithReport(opts)
				testutil.NoError(t, err)
				if plain, err := Build(opts); err != nil || !bytes.Equal(raw, plain) {
					t.Fatalf("preview diverged from deployment: %v", err)
				}
				cfg, err := decodeConfig(raw)
				testutil.NoError(t, err)
				dns, _ := cfg["dns"].(map[string]any)
				wantDNS, owner := tc.wantDNS, tc.input
				if tun {
					wantDNS, owner = true, EditSourceTUN
				}
				if dns["enable"] != wantDNS || cfg["ipv6"] != false || cfg["tcp-concurrent"] != nil {
					t.Fatalf("unexpected settings or TUN values with TUN=%v", tun)
				}
				if report.Ownership["dns.enable"] != (FieldOwnership{tc.input, owner}) || report.Ownership["ipv6"].Effective != EditSourceSettings {
					t.Fatalf("incorrect provenance with TUN=%v: %v", tun, report.Ownership)
				}
				var want []string
				if tun && tc.wantDNS != true && (tc.input == EditSourceOverlay || tc.input == EditSourceGlobalOverlay) {
					want = []string{"dns.enable"}
				}
				if !slices.Equal(report.Managed, want) {
					t.Fatalf("TUN=%v: managed paths %v, want %v", tun, report.Managed, want)
				}
			}
		})
	}
}

func TestBuildOwnershipUsesLastAuthoredLayerEvenForInvalidDrafts(t *testing.T) {
	opts := buildOptions("mode: rule\nprofile: {store-selected: true}")
	opts.GlobalOverride = []byte("dns: {listen: ''}\nsecret: example\nipv6: false\ntls: {private-key: example}\n")
	opts.Overrides = []byte("ipv6: true\nprofile: {store-fake-ip: null}\ntcp-concurrent: true\n")
	for _, invalid := range []bool{false, true} {
		if invalid {
			opts.Edits.Rules.Prepend = []string{"MATCH,missing"}
		}
		raw, report, err := BuildWithReport(opts)
		if (err != nil) != invalid {
			t.Fatalf("invalid=%v: unexpected result: %v", invalid, err)
		}
		want := []string{"dns.listen", "ipv6", "secret", "tls.private-key"}
		if !slices.Equal(report.Managed, want) {
			t.Fatalf("managed paths %v, want %v", report.Managed, want)
		}
		for _, path := range want {
			input := EditSourceGlobalOverlay
			if path == "ipv6" {
				input = EditSourceOverlay
			}
			if report.Ownership[path] != (FieldOwnership{input, EditSourceSettings}) {
				t.Errorf("unexpected policy for %s: %v", path, report.Ownership[path])
			}
		}
		if !invalid {
			cfg, err := decodeConfig(raw)
			if err != nil || cfg["tcp-concurrent"] != true || cfg["ipv6"] != true || cfg["secret"] != opts.Secret {
				t.Fatalf("instance settings lost: %v", err)
			}
		}
	}
}

func TestBuildOwnershipTracksTUNResolverDefaults(t *testing.T) {
	for _, key := range []string{"nameserver", "default-nameserver"} {
		path := "dns." + key
		field := func(value string) string { return "dns: {" + key + ": " + value + "}" }
		for _, tc := range []struct {
			name, base, global, local string
			input                     EditSource
			value                     any
		}{
			{"absent", "mode: rule", "", "", "", nil},
			{"source null", field("null"), "", "", EditSourceBase, nil},
			{"global null", field("[192.0.2.1]"), field("null"), "dns: {ipv6: false}", EditSourceGlobalOverlay, nil},
			{"profile null", "mode: rule", field("[192.0.2.1]"), field("null"), EditSourceOverlay, nil},
			{"cleared parent", field("[192.0.2.1]"), field("null"), "dns: null", "", nil},
			{"empty list", "mode: rule", field("null"), field("[]"), EditSourceOverlay, []any{}},
			{"supplied", "mode: rule", field("[192.0.2.1]"), "", EditSourceGlobalOverlay, []any{"192.0.2.1"}},
		} {
			t.Run(key+"/"+tc.name, func(t *testing.T) {
				opts := buildOptions(tc.base)
				opts.GlobalOverride, opts.Overrides = []byte(tc.global), []byte(tc.local)

				for _, tun := range []bool{false, true, false} {
					opts.TUN = tun
					raw, report, err := BuildWithReport(opts)
					testutil.NoError(t, err)
					if plain, err := Build(opts); err != nil || !bytes.Equal(plain, raw) {
						t.Fatalf("TUN=%v: preview diverged from deployment: %v", tun, err)
					}
					cfg, err := decodeConfig(raw)
					testutil.NoError(t, err)
					dns, _ := cfg["dns"].(map[string]any)
					want, owner := tc.value, tc.input

					if !reflect.DeepEqual(dns[key], want) {
						t.Fatalf("TUN=%v: upstream selection changed", tun)
					}
					if got, ok := report.Ownership[path]; !ok || got != (FieldOwnership{Input: tc.input, Effective: owner}) {
						t.Fatalf("TUN=%v: incorrect ownership for %s: %+v", tun, path, got)
					}
					managed := false
					if slices.Contains(report.Managed, path) != managed {
						t.Fatalf("TUN=%v: wrong overridden fields: %v", tun, report.Managed)
					}
				}
			})
		}
	}
}

func TestBuildOwnershipAppliesInstanceDNSBeforeTUNDefaults(t *testing.T) {
	opts := buildOptions("dns: {nameserver: [192.0.2.1]}")
	opts.GlobalOverride = []byte("dns: {default-nameserver: null}")
	opts.Overrides = []byte("dns: {nameserver: null}")
	opts.TUN = true
	opts.DNSOverride = DNSOverride{Enabled: true, Nameservers: "192.0.2.2"}
	for _, invalid := range []bool{false, true} {
		if invalid {
			opts.Edits.Rules.Prepend = []string{"MATCH,missing"}
		}
		raw, report, err := BuildWithReport(opts)
		if (err != nil) != invalid {
			t.Fatalf("invalid=%v: unexpected result: %v", invalid, err)
		}
		if report.Ownership["dns.nameserver"] != (FieldOwnership{Input: EditSourceOverlay, Effective: EditSourceSettings}) ||
			report.Ownership["dns.default-nameserver"] != (FieldOwnership{Input: EditSourceGlobalOverlay, Effective: EditSourceGlobalOverlay}) ||
			!slices.Equal(report.Managed, []string{"dns.nameserver"}) ||
			report.Ownership["dns.enable"].Effective != EditSourceTUN {
			t.Fatalf("invalid=%v: wrong instance or TUN resolver ownership", invalid)
		}
		if !invalid {
			cfg, err := decodeConfig(raw)
			testutil.NoError(t, err)
			dns := cfg["dns"].(map[string]any)
			if !reflect.DeepEqual(dns["nameserver"], []any{"192.0.2.2"}) ||
				dns["default-nameserver"] != nil {
				t.Fatal("TUN changed the configured upstream or added a bootstrap upstream")
			}
		}
	}
}

func TestAdvancedSettingsFollowYAMLLayers(t *testing.T) {
	opts := buildOptions("mode: rule")
	check := func(want map[string]any, fakeIP any) {
		t.Helper()
		raw, report, err := BuildWithReport(opts)
		testutil.NoError(t, err)
		if len(report.Managed) != 0 {
			t.Fatalf("native overrides reported as managed: %v", report.Managed)
		}
		// Ordinary instance edits must not materialize or reset YAML-only fields.
		general := DefaultGeneralSettings()
		general.UnifiedDelay = "on"
		edited, err := WithGeneralSettings(raw, general)
		testutil.NoError(t, err)
		for _, data := range [][]byte{raw, edited} {
			cfg, err := decodeConfig(data)
			testutil.NoError(t, err)
			for _, key := range []string{"tcp-concurrent", "disable-keep-alive", "keep-alive-idle", "keep-alive-interval", "find-process-mode", "etag-support", "geodata-loader"} {
				got, exists := cfg[key]
				value, set := want[key]
				if got != value || exists != set {
					t.Errorf("%s = %v (present %t), want %v (present %t)", key, got, exists, value, set)
				}
			}
			profile, _ := cfg["profile"].(map[string]any)
			if profile["store-fake-ip"] != fakeIP || (fakeIP != nil && profile["store-selected"] != false) || (fakeIP == nil && cfg["profile"] != nil) {
				t.Errorf("unexpected profile mapping: %v", profile)
			}
		}
	}
	check(nil, nil)
	opts.Base = []byte(`tcp-concurrent: true
disable-keep-alive: true
keep-alive-idle: 42
keep-alive-interval: 13
find-process-mode: always
etag-support: false
geodata-loader: standard
profile: {store-selected: false, store-fake-ip: true}
`)
	source := map[string]any{
		"tcp-concurrent": true, "disable-keep-alive": true, "keep-alive-idle": 42, "keep-alive-interval": 13,
		"find-process-mode": "always", "etag-support": false, "geodata-loader": "standard",
	}
	check(source, true)
	opts.GlobalOverride = []byte(`tcp-concurrent: false
disable-keep-alive: false
keep-alive-idle: 0
keep-alive-interval: 4
find-process-mode: off
etag-support: true
geodata-loader: memconservative
profile: {store-fake-ip: false}
`)
	global := map[string]any{
		"tcp-concurrent": false, "disable-keep-alive": false, "keep-alive-idle": 0, "keep-alive-interval": 4,
		"find-process-mode": "off", "etag-support": true, "geodata-loader": "memconservative",
	}
	check(global, false)
	opts.Overrides = []byte("tcp-concurrent: true\nprofile: {store-fake-ip: true}\nkeep-alive-interval: 7\n")
	global["tcp-concurrent"], global["keep-alive-interval"] = true, 7
	check(global, true)
	opts.GlobalOverride, opts.Overrides = nil, nil
	check(source, true)
}
