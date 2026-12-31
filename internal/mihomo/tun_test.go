package mihomo

import (
	"bytes"
	"reflect"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTUNIPv4OnlyRequiresExplicitEmptyIPv6Addresses(t *testing.T) {
	for _, tc := range []struct {
		tun  string
		only bool
	}{
		{"enable: true", false},
		{"enable: true, inet6-address: null", false},
		{"enable: true, inet6-address: ['fdfe:dcba:9876::1/126']", false},
		{"enable: true, inet6-address: []", true},
		{"enable: false, inet6-address: []", false},
	} {
		for _, ipv6 := range []string{"true", "false"} {
			raw := []byte("ipv6: " + ipv6 + "\ntun: {" + tc.tun + "}")
			applied, err := ReadAppliedConfig(raw, "", DefaultGeneralSettings())
			testutil.NoError(t, err)
			if applied.TUNIPv4Only != tc.only {
				t.Errorf("ipv6=%s, tun={%s}: IPv4 only=%v", ipv6, tc.tun, applied.TUNIPv4Only)
			}
		}
	}
	if _, err := ReadAppliedConfig([]byte("tun: {enable: true, inet6-address: '[]'}"), "", DefaultGeneralSettings()); err == nil {
		t.Fatal("accepted a scalar instead of an IPv6 prefix list")
	}
}

func TestTUNIPv4OnlyKeepsIndependentIPv6Settings(t *testing.T) {
	for _, global := range []string{"on", "off"} {
		for _, dns := range []string{"on", "off"} {
			opts := buildOptions("dns: {enable: true, enhanced-mode: fake-ip}")
			opts.TUN, opts.TUNIPv4Only = true, true
			opts.General = DefaultGeneralSettings()
			opts.General.IPv6 = global
			opts.DNSOverride = DNSOverride{Enabled: true, IPv6: dns}
			raw, err := Build(opts)
			testutil.NoError(t, err)
			cfg, err := decodeConfig(raw)
			testutil.NoError(t, err)
			if cfg["ipv6"] != (global == "on") || cfg["dns"].(map[string]any)["ipv6"] != (dns == "on") {
				t.Errorf("IPv4-only TUN overrode global=%s, DNS=%s", global, dns)
			}
		}
	}
}

func TestTUNSettingsReplaceAllTenFieldsInEveryYAMLLayer(t *testing.T) {
	const input = `tun:
  enable: true
  device: Foreign
  stack: system
  mtu: 9000
  auto-route: false
  auto-redirect: true
  auto-detect-interface: false
  strict-route: true
  dns-mode: disabled
  dns-hijack: []
  route-exclude-address: [192.0.2.0/24]
  inet4-route-exclude-address: [198.51.100.0/24]
  inet6-route-exclude-address: ['fd00::/8']
  route-exclude-address-set: [private]
  include-uid: [1001]
  iproute2-table-index: 2525
  future-option: {keep: 1}
`
	for _, layer := range []EditSource{EditSourceBase, EditSourceGlobalOverlay, EditSourceOverlay} {
		opts := buildOptions("mode: rule")
		switch layer {
		case EditSourceBase:
			opts.Base = []byte(input)
		case EditSourceGlobalOverlay:
			opts.GlobalOverride = []byte(input)
		case EditSourceOverlay:
			opts.Overrides = []byte(input)
		}
		raw, report, err := BuildWithReport(opts)
		testutil.NoError(t, err)
		plain, err := Build(opts)
		testutil.NoError(t, err)
		if !bytes.Equal(raw, plain) {
			t.Fatalf("%s: preview and build differ", layer)
		}
		cfg, err := decodeConfig(raw)
		testutil.NoError(t, err)
		want := map[string]any{
			"enable":                    false,
			"route-exclude-address-set": []any{"private"}, "include-uid": []any{1001},
			"iproute2-table-index": 2525, "future-option": map[string]any{"keep": 1},
		}
		if !reflect.DeepEqual(cfg["tun"], want) {
			t.Fatalf("%s: TUN defaults or advanced settings differ: %#v", layer, cfg["tun"])
		}
		var conflicts []string
		for _, key := range append(append(TUNSettingKeys(), "enable"), tunExcludeAliases[:]...) {
			path := "tun." + key
			source := EditSourceSettings
			if key == "enable" {
				source = EditSourceTUN
			}
			if got := report.Ownership[path]; got.Input != layer || got.Effective != source {
				t.Errorf("%s: %s ownership %+v", layer, key, got)
			}
			_, present := report.TUNFields[key]
			if present != (key == "enable") || TUNFieldText(report.TUNFields[key]) != TUNFieldText(want[key]) {
				t.Errorf("%s: %s leaked into preview", layer, key)
			}
			if layer != EditSourceBase {
				conflicts = append(conflicts, path)
			}
		}
		slices.Sort(conflicts)
		if !slices.Equal(report.Managed, conflicts) || report.Ownership["tun.include-uid"].Effective != layer {
			t.Fatalf("%s: wrong conflicts or advanced ownership: %v", layer, report.Managed)
		}
	}
}

func TestTUNWritesOnlyTheExplicitChoiceEvenWhenItMatchesTheDefault(t *testing.T) {
	for _, tc := range []struct {
		key, input string
		want       any
	}{
		{"device", "Meta", "Meta"},
		{"stack", "mips", "mips"},
		{"mtu", "9000", 9000},
		{"auto-route", "true", true},
		{"auto-redirect", "false", false},
		{"auto-detect-interface", "true", true},
		{"strict-route", "false", false},
		{"dns-mode", "disabled", "disabled"},
		{"dns-hijack", "any:53", []any{"any:53"}},
		{"dns-hijack", "", []any{}},
		{"route-exclude-address", "", []any{}},
	} {
		t.Run(tc.key+"/"+tc.input, func(t *testing.T) {
			opts := buildOptions("tun: {device: foreign, auto-route: false}")
			opts.GlobalOverride = []byte("tun: {stack: system, dns-hijack: [], auto-redirect: true}")
			opts.Overrides = []byte("tun: {inet4-route-exclude-address: [192.0.2.0/24], mtu: 1450, include-uid: [1001]}")
			var empty TUNSettings
			saved, err := empty.With(tc.key, tc.input)
			testutil.NoError(t, err)
			same, err := empty.With(tc.key, tc.input)
			testutil.NoError(t, err)
			if saved.Equal(empty) || !saved.Equal(same) {
				t.Fatal("saved choice was confused with an omitted key or compared by pointer")
			}
			opts.TUNSettings = saved
			raw, report, err := BuildWithReport(opts)
			testutil.NoError(t, err)
			cfg, err := decodeConfig(raw)
			testutil.NoError(t, err)
			want := map[string]any{"enable": false, "include-uid": []any{1001}, tc.key: tc.want}
			if !reflect.DeepEqual(cfg["tun"], want) {
				t.Fatalf("single edit yielded %#v", cfg["tun"])
			}
			for _, key := range TUNSettingKeys() {
				if !reflect.DeepEqual(report.TUNFields[key], saved.SavedValue(key)) {
					t.Fatalf("preview differs for %s", key)
				}
			}
		})
	}
}

func TestTUNSettingsWinOverMergedYAMLAndPreserveAdvancedOptions(t *testing.T) {
	opts := buildOptions("tun: {include-uid: [1001], future-option: {keep: 1}}")
	opts.GlobalOverride = []byte("tun: {enable: true, device: Foreign, mtu: 9000, future-option: {extra: 2}}")
	opts.Overrides = []byte("tun: {stack: gvisor, dns-mode: native, dns-hijack: ['any:53'], include-uid: [1002]}")
	opts.TUN = true
	opts.TUNSettings = TUNSettings{
		Device: "MyTun", Stack: "mixed", MTU: 1500, AutoRoute: new(false), AutoRedirect: new(false),
		AutoDetectInterface: new(false), StrictRoute: new(true), DNSMode: "disabled",
		DNSHijack: new([]string{}), RouteExcludeAddress: new([]string{"192.0.2.0/24"}),
	}
	raw, report, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	if !slices.Equal(report.Managed, []string{"tun.device", "tun.dns-hijack", "tun.dns-mode", "tun.mtu", "tun.stack"}) {
		t.Fatalf("wrong conflicts: %v", report.Managed)
	}
	cfg, err := decodeConfig(raw)
	testutil.NoError(t, err)
	want := map[string]any{
		"enable": true, "device": "MyTun", "mtu": 1500, "stack": "mixed",
		"auto-route": false, "auto-redirect": false, "auto-detect-interface": false, "strict-route": true,
		"dns-mode": "disabled", "dns-hijack": []any{}, "route-exclude-address": []any{"192.0.2.0/24"},
		"include-uid": []any{1002}, "future-option": map[string]any{"keep": 1, "extra": 2},
	}
	if !reflect.DeepEqual(cfg["tun"], want) || cfg["dns"].(map[string]any)["enable"] != false {
		t.Fatalf("merged TUN: %#v", cfg["tun"])
	}
	opts.Base, opts.TUN = raw, false
	off, err := report.TUNRestore.Reapply(opts)
	testutil.NoError(t, err)
	if !TUNSwitchOnly(raw, off) {
		t.Fatal("disabling without a recipe changed instance or advanced settings")
	}
}

func TestTUNClearingDNSModeOmitsKeyAfterMerge(t *testing.T) {
	opts := buildOptions("tun: {dns-mode: disabled}")
	opts.GlobalOverride = []byte("tun: {dns-mode: hijack}")
	opts.Overrides = []byte("tun: {dns-mode: native}")
	opts.TUN = true
	opts.TUNSettings.DNSMode = "native"
	cleared, err := opts.TUNSettings.With("dns-mode", "")
	testutil.NoError(t, err)
	if _, err := opts.TUNSettings.With("dns-mode", "auto"); err == nil {
		t.Fatal("a display label must not be accepted as dns-mode")
	}
	opts.TUNSettings = cleared
	for _, autoRoute := range []bool{true, false} {
		opts.TUNSettings.AutoRoute = &autoRoute
		tun := builtConfig(t, opts)["tun"].(map[string]any)
		if value, present := tun["dns-mode"]; present {
			t.Fatalf("auto-route=%t: clearing dns-mode wrote %v", autoRoute, value)
		}
	}
}

func TestTUNAutomaticValuesAndAdvancedAddressing(t *testing.T) {
	opts := buildOptions("mode: rule")
	opts.TUN = true
	cfg := builtConfig(t, opts)
	if !reflect.DeepEqual(cfg["dns"], map[string]any{"enable": true, "listen": ""}) {
		t.Fatalf("unexpected defaults: %#v %#v", cfg["tun"], cfg["dns"])
	}
	opts.TUNIPv4Only = true
	tun := builtConfig(t, opts)["tun"].(map[string]any)
	if list, ok := tun["inet6-address"].([]any); !ok || len(list) != 0 {
		t.Fatalf("unavailable IPv6 not suppressed: %#v", tun)
	}
	opts.TUNIPv4Only = false
	opts.Base = []byte("tun: {inet6-address: []}")
	opts.TUNSettings = TUNSettings{DNSHijack: new([]string{}), DNSMode: "disabled"}
	cfg = builtConfig(t, opts)
	if cfg["dns"].(map[string]any)["enable"] != false || cfg["tun"].(map[string]any)["inet6-address"] == nil {
		t.Fatal("explicit empty lists were lost")
	}
	opts.Base = []byte("tun: {inet6-address: ['2001:db8::1/126']}")
	cfg = builtConfig(t, opts)
	if cfg["tun"].(map[string]any)["inet6-address"].([]any)[0] != "2001:db8::1/126" {
		t.Fatal("explicit IPv6 address lost")
	}
	opts.TUNIPv4Only = true
	if _, err := Build(opts); err == nil {
		t.Fatal("unusable explicit IPv6 address accepted")
	}
}

func TestTUNSwitchOnlyRequiresNoCoupledChanges(t *testing.T) {
	for _, tc := range []struct {
		src      string
		settings TUNSettings
		only     bool
	}{
		{"mode: rule", TUNSettings{}, false},
		{"dns: {enable: true, nameserver: [192.0.2.1]}", TUNSettings{}, true},
		{"tun: {dns-hijack: [], dns-mode: disabled}", TUNSettings{}, false},
		{"tun: {dns-hijack: []}", TUNSettings{DNSMode: "disabled"}, false},
		{"tun: {auto-route: true}", TUNSettings{AutoRoute: new(false)}, false},
		{"mode: rule", TUNSettings{DNSMode: "disabled", DNSHijack: new([]string{})}, true},
		{"mode: rule", TUNSettings{AutoRoute: new(false), DNSHijack: new([]string{})}, true},
	} {
		opts := buildOptions(tc.src)
		opts.TUNSettings = tc.settings
		off, err := Build(opts)
		testutil.NoError(t, err)
		opts.TUN = true
		on, err := Build(opts)
		testutil.NoError(t, err)
		if TUNSwitchOnly(off, on) != tc.only || TUNSwitchOnly(on, off) != tc.only || TUNSwitchOnly(on, on) {
			t.Errorf("patch decision for %s with %+v", tc.src, tc.settings)
		}
		opts.TUNIPv4Only = true
		v4, err := Build(opts)
		testutil.NoError(t, err)
		if TUNSwitchOnly(off, v4) {
			t.Fatal("changing address family needs full reload")
		}
	}
}

func TestTUNSettingInput(t *testing.T) {
	if settings, err := (TUNSettings{}).With("dns-hijack", "any:53，tcp://any:53"); err != nil || len(*settings.DNSHijack) != 2 {
		t.Fatal("full-width comma should separate DNS addresses")
	}
	for _, key := range TUNSettingKeys() {
		value := map[string]string{"device": "UserTun", "mtu": "1500", "stack": "gVisor", "dns-mode": "native", "dns-hijack": "any:53, tcp://any:53", "route-exclude-address": "10.0.0.0/8\nfd00::/8"}[key]
		if value == "" {
			value = "false"
		}
		s, err := (TUNSettings{}).With(key, value)
		testutil.NoError(t, err)
		if s.Value(key) == nil {
			t.Errorf("missing edited value for %q", key)
		}
	}
	for key, val := range map[string]string{"device": "foo/bar", "stack": "other", "mtu": "3", "dns-mode": "unknown", "dns-hijack": "not a host", "route-exclude-address": "10.0.0.1", "auto-route": "no", "enable": "true"} {
		if _, err := (TUNSettings{}).With(key, val); err == nil {
			t.Errorf("accepted invalid %s", key)
		}
	}
	if err := (TUNSettings{AutoRoute: new(false), AutoRedirect: new(true)}).Validate(); err == nil {
		t.Fatal("accepted redirection without routing")
	}
	for _, src := range []string{"tun: {file-descriptor: 3}", "tun: []", "listeners: [{type: TUN}]"} {
		opts := buildOptions(src)
		opts.TUN = true
		if _, err := Build(opts); err == nil {
			t.Errorf("accepted invalid tun layer %s", src)
		}
	}
}

func TestTUNImpactPreviewAndReadbackUseTheSameDNSDefaults(t *testing.T) {
	for _, tc := range []struct {
		fields                   string
		manual, system, resolver bool
	}{
		{"", false, true, true},
		{"auto-route: false", true, false, true},
		{"dns-mode: disabled", false, false, true},
		{"dns-hijack: []", false, true, true},
		{"auto-route: false, dns-hijack: []", true, false, false},
		{"auto-route: false, dns-mode: native, dns-hijack: []", true, true, true},
		{"dns-mode: hijack, dns-hijack: []", false, true, true},
		{"dns-mode: disabled, dns-hijack: []", false, false, false},
		{"dns-mode: unknown, dns-hijack: []", false, true, true},
		{"dns-mode: unknown, auto-route: false, dns-hijack: []", true, false, false},
		{"dns-mode: disabled, dns-hijack: [any:53]", false, false, true},
	} {
		raw := []byte("tun: {enable: false, " + tc.fields + "}")
		view, err := ReadAppliedConfig(raw, "", DefaultGeneralSettings())
		testutil.NoError(t, err)
		cfg, err := ReadTUNConfig(raw)
		testutil.NoError(t, err)
		if view.TUNImpact.ManualRoutes != tc.manual || view.TUNImpact.SystemDNS != tc.system || cfg.NeedsDNS() != tc.resolver {
			t.Fatalf("%q: preview=%+v resolver=%v", tc.fields, view.TUNImpact, cfg.NeedsDNS())
		}
	}
}

func TestTUNReadbackDistinguishesDefaultHijackFromExplicitEmpty(t *testing.T) {
	expected, err := ReadTUNConfig([]byte("tun: {enable: true}"))
	testutil.NoError(t, err)
	actual := TUNConfig{Stack: "Mips", AutoRoute: true, AutoDetectInterface: true, DNSHijack: []string{"any:53"}}
	if !expected.Matches(actual) {
		t.Fatal("core defaults must match either spelling of the wildcard DNS address")
	}
	actual.DNSHijack = nil
	if expected.Matches(actual) {
		t.Fatal("missing DNS interception matched the default")
	}
	explicit, err := ReadTUNConfig([]byte("tun: {enable: true, dns-hijack: []}"))
	testutil.NoError(t, err)
	if !explicit.Matches(actual) || explicit.Matches(expected) {
		t.Fatal("explicit empty list did not disable DNS interception")
	}
}

func TestTUNEquivalentOverrideValuesDoNotWarn(t *testing.T) {
	opts := buildOptions("mode: rule")
	opts.GlobalOverride = []byte(`tun:
  device: ""
  mtu: 0
  dns-mode: ""
  inet4-route-exclude-address: []
  inet6-route-exclude-address: null
`)
	_, automatic, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	if len(automatic.Managed) != 0 {
		t.Fatalf("automatic values triggered diagnostics: %v", automatic.Managed)
	}
	for _, key := range []string{"device", "mtu", "dns-mode"} {
		if _, ok := automatic.TUNFields[key]; ok || automatic.Ownership["tun."+key].Effective != EditSourceSettings {
			t.Errorf("automatic value for %s was not controlled by settings", key)
		}
	}
	opts.GlobalOverride = nil
	opts.Overrides = []byte(`tun:
  stack: gVisor
  device: Meta
  route-exclude-address: ["fd00:0000::/8", "192.0.2.0/24"]
  dns-hijack: ["tcp://0.0.0.0:53", "0.0.0.0:53"]
`)
	opts.TUNSettings = TUNSettings{
		Stack: "gvisor", Device: "meta",
		RouteExcludeAddress: new([]string{"192.0.2.0/24", "fd00::/8"}),
		DNSHijack:           new([]string{"any:53", "tcp://any:53"}),
	}
	_, report, err := BuildWithReport(opts)
	testutil.NoError(t, err)
	if !slices.Equal(report.Managed, []string{"tun.device"}) {
		t.Fatalf("only device names differed: %v", report.Managed)
	}
	if report.Ownership["tun.stack"].Effective != EditSourceSettings || report.TUNFields["stack"] != "gvisor" {
		t.Fatal("equivalent values must retain the selected source")
	}
}

func TestTUNReadbackNormalizesPrefixesWithoutLosingHostOrPrefixLength(t *testing.T) {
	request := TUNConfig{Inet6Address: []string{"fd00:0000:0000:0000::1/126"}, RouteExcludeAddress: []string{"2001:0db8::/32"}}
	actual := TUNConfig{Inet6Address: []string{"fd00::1/126"}, RouteExcludeAddress: []string{"2001:db8::/32"}}
	if !request.Matches(actual) {
		t.Error("rejected equivalent IPv6 prefix spellings")
	}
	for _, address := range []string{"fd00::2/126", "fd00::1/127"} {
		actual.Inet6Address = []string{address}
		if request.Matches(actual) {
			t.Errorf("accepted a different interface address %s", address)
		}
	}
}

func TestTUNRestorePreservesOrdinaryPolicyWithoutRecipe(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		only        bool
		settings    TUNSettings
	}{
		{"defaults", "mode: rule\n", true, TUNSettings{}},
		{"omitted DNS switch", "dns: {nameserver: [system], enhanced-mode: redir-host}\n", true, TUNSettings{}},
		{"explicit false", "dns: {enable: false, ipv6: false, enhanced-mode: fake-ip}\n", true, TUNSettings{}},
		{"explicit true and empty addresses", "dns: {enable: true}\ntun: {inet6-address: [], device: BlueTun}\n", true, TUNSettings{}},
		{"explicit IPv6 addresses", "tun: {inet6-address: ['fd00:21::1/126']}\n", false, TUNSettings{}},
		{"null block", "dns: null\ntun: {inet6-address: null}\n", true, TUNSettings{}},
		{"null switch", "dns: {enable: null}\n", true, TUNSettings{}},
		{"no interception", "dns: {enable: false}\n", false, TUNSettings{DNSMode: "disabled", DNSHijack: new([]string{})}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := buildOptions(tc.input)
			opts.TUNSettings = tc.settings
			before, err := Build(opts)
			testutil.NoError(t, err)
			opts.TUN, opts.TUNIPv4Only = true, tc.only
			active, view, err := BuildWithReport(opts)
			testutil.NoError(t, err)
			// Activation from an ordinary deployment must capture the same
			// substitutions as a build that still had all pinned inputs.
			var restore TUNRestore
			opts.Base = before
			again, err := restore.Reapply(opts)
			testutil.NoError(t, err)
			if restore != view.TUNRestore || !bytes.Equal(active, again) {
				t.Fatal("emergency activation differs from the profile build")
			}
			restored, err := restore.Reapply(BuildOptions{Base: active, TUNSettings: opts.TUNSettings})
			testutil.NoError(t, err)
			if restore != (TUNRestore{}) || !bytes.Equal(before, restored) {
				t.Fatal("a temporary DNS or IPv6 change outlived TUN")
			}
		})
	}
}

func TestTUNRestoreReprobesOnlyAutomaticAddresses(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		opts := buildOptions("dns: {enable: false}\n")
		if explicit {
			opts.Overrides = []byte("tun: {inet6-address: []}")
		}
		before, err := Build(opts)
		testutil.NoError(t, err)
		opts.TUN, opts.TUNIPv4Only = true, true
		data, view, err := BuildWithReport(opts)
		testutil.NoError(t, err)
		for _, only := range []bool{false, true, false} {
			opts.Base, opts.TUNIPv4Only = data, only
			data, err = view.TUNRestore.Reapply(opts)
			testutil.NoError(t, err)
			cfg, err := ReadTUNConfig(data)
			testutil.NoError(t, err)
			if (cfg.Inet6Address != nil) != (only || explicit) {
				t.Errorf("wrong address policy after route change (authored=%t, IPv4-only=%t)", explicit, only)
			}
		}
		restored, err := view.TUNRestore.Reapply(BuildOptions{Base: data})
		testutil.NoError(t, err)
		if !bytes.Equal(restored, before) {
			t.Error("family changes replaced the ordinary DNS or address policy")
		}
	}
}
