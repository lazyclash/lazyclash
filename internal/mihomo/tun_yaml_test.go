package mihomo

import (
	"errors"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTUNYAMLOnlyExplicitFields(t *testing.T) {
	all := TUNSettings{
		Device: "Vpn1", Stack: "mips", MTU: 1500, AutoRoute: new(true),
		AutoRedirect: new(false), AutoDetectInterface: new(false), StrictRoute: new(false),
		DNSMode: "disabled", DNSHijack: new([]string{"any:53", "tcp://[::1]:53"}),
		RouteExcludeAddress: new([]string{"192.0.2.0/24", "fd00::/8"}),
	}
	for _, draft := range []TUNSettings{
		{}, {MTU: 1500}, {DNSHijack: new([]string{}), StrictRoute: new(false)}, all,
	} {
		text, err := draft.YAMLText("")
		testutil.NoError(t, err)
		if strings.Contains(text, "enable:") || draft == (TUNSettings{}) && text != "tun: {}\n" {
			t.Fatalf("unexpected defaults or switch in %q", text)
		}
		got, err := ParseTUNSettingsYAML(text)
		testutil.NoError(t, err)
		if !got.Equal(draft) {
			t.Fatalf("round trip lost an explicit choice: %s", text)
		}
	}
}

func TestTUNYAMLFormKeepsDraftAndRemovesKeys(t *testing.T) {
	const input = "# instance\ntun:\n  stack: mixed # keep\n  mtu: 1420 # adjust\n  dns-hijack: []\n  strict-route: false\n"
	draft, err := ParseTUNSettingsYAML(input)
	testutil.NoError(t, err)
	unchanged, err := draft.YAMLText(input)
	testutil.NoError(t, err)
	if unchanged != input {
		t.Fatal("opening the form reformatted the document")
	}
	draft.MTU, draft.StrictRoute, draft.AutoRoute = 1500, nil, new(false)
	text, err := draft.YAMLText(input)
	testutil.NoError(t, err)
	for _, want := range []string{"# instance", "stack: mixed # keep", "mtu: 1500 # adjust", "dns-hijack: []", "auto-route: false"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	got, err := ParseTUNSettingsYAML(text)
	testutil.NoError(t, err)
	if strings.Contains(text, "strict-route") || !draft.Equal(got) {
		t.Fatal("form edits did not replace the previous YAML values")
	}
	got, err = ParseTUNSettingsYAML("tun: {strict-route: &flag false, auto-route: *flag}")
	testutil.NoError(t, err)
	got.StrictRoute = nil
	text, err = got.YAMLText("tun: {strict-route: &flag false, auto-route: *flag}")
	testutil.NoError(t, err)
	reparsed, err := ParseTUNSettingsYAML(text)
	testutil.NoError(t, err)
	if !got.Equal(reparsed) {
		t.Fatal("removing the anchor corrupted an independent choice")
	}
}

func TestTUNYAMLRejectsOtherFieldsAndAmbiguousValues(t *testing.T) {
	for _, text := range []string{
		"", "tun:", "tun: []", "dns: {}", "tun: {}\nother: private-value", "tun: {}\n---\ntun: {}",
		"tun: {mtu: 1500, mtu: 1420}", "tun: {mtu: 1500}\ntun: {}", "tun: !custom {mtu: 1500}",
		"tun: {device: ''}", "tun: {device: true}", "tun: {device: ' Vpn1'}", "tun: {device: 'vpn/1'}",
		"tun: {stack: private-value}", "tun: {dns-mode: auto}", "tun: {mtu: '1500'}", "tun: {mtu: 0}",
		"tun: {mtu: 1.5}", "tun: {mtu: 65536}", "tun: {strict-route: 'false'}", "tun: {auto-route: null}",
		"tun: {auto-route: false, auto-redirect: true}", "tun: {auto-redirect: true, auto-route: false}",
		"tun: {dns-hijack: 'any:53'}", "tun: {dns-hijack: ['any:53, any:54']}", "tun: {dns-hijack: ['any:0']}",
		"tun: {route-exclude-address: [1]}", "tun: {route-exclude-address: ['']}", "tun: {route-exclude-address: ['private-value']}",
		"tun: {<<: {enable: true}}", "tun: !!set {}", "tun: {file-descriptor: 1}", "tun: {private-value: 1}", "tun: [private-value",
	} {
		_, err := ParseTUNSettingsYAML(text)
		if err == nil || strings.Contains(err.Error(), "private-value") {
			t.Errorf("invalid input accepted or disclosed for %q: %v", text, err)
		}
	}
	for field, kind := range map[string]string{
		"enable: false": "tunSwitch", "include-uid: [1001]": "tunAdvanced",
		"inet4-route-exclude-address: []": "tunAlias", "inet6-route-exclude-address: []": "tunAlias",
		"mtu: no": "tunValue", "route-exclude-address: [bad]": "tunField",
		"dns-mode: auto": "tunDNSMode", "stack: other": "tunStack",
	} {
		_, err := ParseTUNSettingsYAML("tun:\n  " + field)
		var issue *diag.Error
		if !errors.As(err, &issue) || issue.Code != "diagnostic.settings."+kind {
			t.Errorf("%s should have an actionable diagnostic, got %v", field, err)
		}
	}
}
