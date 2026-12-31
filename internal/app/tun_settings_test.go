package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestSnapshotCarriesSavedTUNSettingsForItsGeneration(t *testing.T) {
	ctx := t.Context()
	a, _ := installedApp(t)
	before, err := a.Snapshot(ctx)
	testutil.NoError(t, err)
	if before.Generation == "" || before.TUNEditor == nil || *before.TUNEditor != (TUNEditor{Generation: before.Generation}) {
		t.Fatal("the all-default form must be available before the first edit")
	}
	saved := mihomo.TUNSettings{
		Device: "ExampleTun", MTU: 1450, Stack: "mixed", DNSMode: "native",
		AutoRoute: new(true), AutoRedirect: new(true), AutoDetectInterface: new(false), StrictRoute: new(false),
		DNSHijack: new([]string{}), RouteExcludeAddress: new([]string{"192.0.2.0/24"}),
	}
	testutil.NoError(t, a.SaveTUNSettings(ctx, before.TUNEditor.Generation, saved))
	after, err := a.Snapshot(ctx)
	testutil.NoError(t, err)
	editor, err := a.GetTUNSettings(ctx)
	testutil.NoError(t, err)
	if after.Generation == before.Generation || editor.Generation != after.Generation ||
		!reflect.DeepEqual(after.TUNEditor, &editor) || !reflect.DeepEqual(editor.Settings, saved) {
		t.Fatal("snapshot and direct read disagree on the saved TUN form")
	}
	raw, err := json.Marshal(after)
	testutil.NoError(t, err)
	if bytes.Contains(raw, []byte("TUNEditor")) || bytes.Contains(raw, []byte(saved.Device)) {
		t.Fatal("the TUN form leaked into status JSON")
	}
	var unpinned manifest
	if unpinned.tunEditor(after.Generation) != nil {
		t.Fatal("a missing build recipe must not produce an editable default form")
	}
}

func TestSavingAndResettingExplicitTUNDefaultsChangesTheGeneration(t *testing.T) {
	ctx := t.Context()
	a, _ := installedApp(t)
	testutil.NoError(t, editProfileOverrides(t, a, "", []byte("tun: {stack: system, strict-route: true, include-uid: [1001]}")))
	editor, err := a.GetTUNSettings(ctx)
	testutil.NoError(t, err)
	explicit := mihomo.TUNSettings{Stack: "mips", StrictRoute: new(false), RouteExcludeAddress: new([]string{})}
	for _, next := range []mihomo.TUNSettings{explicit, {}} {
		testutil.NoError(t, a.SaveTUNSettings(ctx, editor.Generation, next))
		after, err := a.GetTUNSettings(ctx)
		testutil.NoError(t, err)
		if after.Generation == editor.Generation || !reflect.DeepEqual(after.Settings, next) {
			t.Fatalf("lost a change between an explicit choice and a core default: %+v", after.Settings)
		}
		want := map[string]any{"enable": false, "include-uid": []any{1001}}
		if next.Stack != "" {
			want["stack"], want["strict-route"], want["route-exclude-address"] = "mips", false, []any{}
		}
		if got := appliedConfigFields(t, a)["tun"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("unexpected deployed TUN fields: %#v", got)
		}
		editor = after
	}
}

func TestTUNSettingsOwnDefaultsAndEditsAcrossProfiles(t *testing.T) {
	ctx := t.Context()
	a, service := installedApp(t)
	s := attachTUN(t, a, service)
	a.tunIPv6Available = func(context.Context) bool { return true }
	global := []byte("tun: {enable: true, mtu: 1470, device: NativeA, stack: system, strict-route: true, dns-hijack: ['any:53']}\n")
	testutil.NoError(t, editProfileOverrides(t, a, "", global))
	editor, err := a.GetTUNSettings(ctx)
	testutil.NoError(t, err)
	if editor.Settings != (mihomo.TUNSettings{}) {
		t.Fatal("YAML values were imported as instance settings")
	}
	testutil.NoError(t, a.SaveTUNSettings(ctx, editor.Generation, editor.Settings))
	m, base, err := a.loadCurrent()
	testutil.NoError(t, err)
	if base.target != editor.Generation || m.TUN {
		t.Fatal("opening and saving an unchanged form altered policy")
	}
	settings := mihomo.TUNSettings{MTU: 1500, StrictRoute: new(false), DNSHijack: new([]string{})}
	testutil.NoError(t, a.SaveTUNSettings(ctx, editor.Generation, settings))
	if err := a.SaveTUNSettings(ctx, editor.Generation, mihomo.TUNSettings{}); err == nil {
		t.Fatal("stale draft replaced newer settings")
	}
	testutil.NoError(t, a.SetTUN(ctx, true))
	applyFixtureProfile(t, a, "native")
	scoped := []byte("tun: {enable: false, mtu: 9000, stack: mixed, include-uid: [1001], iproute2-table-index: 2323}\n")
	testutil.NoError(t, editProfileOverrides(t, a, "native", scoped))
	after, err := a.GetTUNSettings(ctx)
	testutil.NoError(t, err)
	if !reflect.DeepEqual(after.Settings, settings) {
		t.Fatalf("editing overrides changed TUN settings: %+v", after)
	}
	document, err := a.GetProfileDocument(ctx, testProfileID(t, a, "native"), ProfileOverrides)
	testutil.NoError(t, err)
	if !bytes.Equal(document.Bytes, scoped) {
		t.Fatal("conflicting overrides were rewritten")
	}
	preview, err := a.ReadRuntimeConfig(ctx)
	testutil.NoError(t, err)
	m, base, err = a.loadCurrent()
	testutil.NoError(t, err)
	if !bytes.Equal(preview, base.raw) || !m.TUN || s.active || len(s.actions) != 0 {
		t.Fatal("preview differed from deployment or changed service state")
	}
	cfg, err := mihomo.ReadTUNConfig(preview)
	testutil.NoError(t, err)
	if cfg.MTU != 1500 || cfg.StrictRoute || cfg.DNSHijack == nil || len(cfg.DNSHijack) != 0 || cfg.Table != 2323 || cfg.Device != "" || cfg.Stack != "mips" {
		t.Fatalf("lost explicit false, empty sequence or advanced setting: %+v", cfg)
	}
	settings.MTU = 0
	testutil.NoError(t, a.SaveTUNSettings(ctx, after.Generation, settings))
	after, err = a.GetTUNSettings(ctx)
	testutil.NoError(t, err)
	if !reflect.DeepEqual(after.Settings, settings) {
		t.Fatal("clearing the MTU changed another field")
	}
	_, base, err = a.loadCurrent()
	testutil.NoError(t, err)
	cfg, err = mihomo.ReadTUNConfig(base.raw)
	testutil.NoError(t, err)
	if cfg.MTU != 0 || cfg.DNSHijack == nil || len(cfg.DNSHijack) != 0 {
		t.Fatal("clearing the MTU restored an override or lost the empty DNS list")
	}
	testutil.NoError(t, a.SaveTUNSettings(ctx, after.Generation, mihomo.TUNSettings{}))
	m, base, err = a.loadCurrent()
	testutil.NoError(t, err)
	cfg, err = mihomo.ReadTUNConfig(base.raw)
	testutil.NoError(t, err)
	if !m.TUN || cfg.MTU != 0 || cfg.Stack != "mips" || cfg.StrictRoute || cfg.Table != 2323 ||
		!reflect.DeepEqual(cfg.DNSHijack, []string{"0.0.0.0:53"}) || m.TUNSettings != (mihomo.TUNSettings{}) {
		t.Fatal("reset lost instance defaults, switch or advanced YAML")
	}
}

func saveTestTUNSettings(t *testing.T, a *App, settings mihomo.TUNSettings) {
	t.Helper()
	editor, err := a.GetTUNSettings(t.Context())
	testutil.NoError(t, err)
	testutil.NoError(t, a.SaveTUNSettings(t.Context(), editor.Generation, settings))
}

func TestTUNResolveFamilyNeverDeletesAnAuthoredList(t *testing.T) {
	for _, addresses := range []string{"[]", "['fd90:1234::1/126']"} {
		a, service := installedApp(t)
		attachTUN(t, a, service)
		a.tunIPv6Available = func(context.Context) bool { return true }
		testutil.NoError(t, editProfileOverrides(t, a, "", []byte("tun: {inet6-address: "+addresses+"}\n")))
		testutil.NoError(t, a.SetTUN(t.Context(), true))
		m, base, err := a.loadCurrent()
		testutil.NoError(t, err)
		a.tunDeviceFamily = func(string) (bool, bool) { return !m.tunIPv4Only, true }
		got, err := a.resolveTUNConfig(t.Context(), m, base.raw)
		testutil.NoError(t, err)
		if !bytes.Equal(got, base.raw) {
			t.Fatal("changed an explicit IPv6 setting")
		}
	}
}

func TestTUNPermissionRollbackProtectsSameBytesInAnotherFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mihomo")
	b := []byte("test")
	testutil.NoError(t, os.WriteFile(path, b, 0700))
	old, err := os.Stat(path)
	testutil.NoError(t, err)
	testutil.NoError(t, os.Rename(path, path+".before"))
	testutil.NoError(t, os.WriteFile(path, b, 0700))
	if err := removePlainCore(path, digest(b), removalIdentity(old)); err == nil {
		t.Fatal("removed unrelated replacement")
	}
	info, err := os.Stat(path)
	testutil.NoError(t, err)
	testutil.NoError(t, removePlainCore(path, digest(b), removalIdentity(info)))
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("did not remove exact staged file")
	}
}

func TestTUNProfileExplicitIPv4OnlyDoesNotRestrictFollowingProfile(t *testing.T) {
	const custom = "tun: {inet6-address: ['fd90:1234::1/126']}\n"
	for _, tc := range []struct {
		name, next                string
		running, upstream, reject bool
	}{
		{"stopped", "", false, true, false},
		{"automatic", "", true, true, false},
		{"explicit", custom, true, true, false},
		{"no egress", "", true, false, false},
		{"invalid explicit", custom, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			svc.active = tc.running
			attachTUN(t, a, svc)
			a.tunIPv6Available = func(context.Context) bool { return tc.upstream }
			testutil.NoError(t, editProfileOverrides(t, a, "", []byte("tun: {inet6-address: []}\n")))
			testutil.NoError(t, a.SetTUN(t.Context(), true))
			m, old, err := a.loadCurrent()
			testutil.NoError(t, err)
			if !m.TUN || !m.tunIPv4Only {
				t.Fatal("initial explicit IPv4 policy not applied")
			}
			a.tunDeviceFamily = func(string) (bool, bool) { return true, tc.running }
			previous := a.HTTP.Transport
			var sent []byte
			a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPut && r.URL.Path == "/configs" {
					var body struct{ Payload string }
					testutil.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					// The test service reads the published -f file on an empty PUT.
					if body.Payload == "" {
						_, config, _ := a.paths()
						sent = read(t, config)
					} else {
						sent = []byte(body.Payload)
					}
				}
				return previous.RoundTrip(r)
			})
			change := editProfileOverrides(t, a, "", []byte(tc.next))
			m, current, err := a.loadCurrent()
			testutil.NoError(t, err)
			if tc.reject {
				if change == nil || old.target != current.target || sent != nil {
					t.Fatal("incompatible IPv6 addresses must fail before publication")
				}
				return
			}
			testutil.NoError(t, change)
			if !m.TUN || m.tunIPv4Only == tc.upstream {
				t.Error("previous profile controlled IPv6 on a different profile")
			}
			if tc.running && tc.upstream && !bytes.Equal(sent, current.raw) {
				t.Error("live payload did not match the published address family")
			}
		})
	}
}

func TestTUNRestoreFollowsProfileEvenWhenActiveYAMLDoesNotChange(t *testing.T) {
	ctx := t.Context()
	a, svc := installedApp(t)
	attachTUN(t, a, svc)
	a.tunIPv6Available = func(context.Context) bool { return false }
	applyFixtureProfile(t, a, "automatic")
	testutil.NoError(t, editProfileOverrides(t, a, "automatic", []byte("dns: {enable: false}\n")))
	addFixtureProfile(t, a, "explicit")
	explicit := []byte("dns: {enable: true}\ntun: {inet6-address: []}\n")
	testutil.NoError(t, editProfileOverrides(t, a, "explicit", explicit))

	before := appliedConfigFields(t, a)
	testutil.NoError(t, a.SetTUN(ctx, true))
	active := appliedConfigFields(t, a)
	check := func(wantChanges bool) {
		t.Helper()
		m, _, err := a.load()
		testutil.NoError(t, err)
		if !m.TUN || !reflect.DeepEqual(appliedConfigFields(t, a), active) {
			t.Fatal("the two profiles must produce identical active configurations")
		}
		if (m.TUNRestore.DNS != "") != wantChanges || (m.TUNRestore.IPv6 != "") != wantChanges {
			t.Fatal("saved substitutions do not belong to the current profile")
		}
	}
	check(true)
	testutil.NoError(t, a.Apply(ctx, "explicit"))
	check(false)
	testutil.NoError(t, a.Apply(ctx, "automatic"))
	check(true)
	testutil.NoError(t, editProfileOverrides(t, a, "automatic", explicit))
	check(false)
	testutil.NoError(t, editProfileOverrides(t, a, "automatic", []byte("dns: {enable: false}\n")))
	check(true)
	testutil.NoError(t, a.SetTUN(ctx, false))
	if !reflect.DeepEqual(appliedConfigFields(t, a), before) {
		t.Fatal("the ordinary policy was not recovered")
	}
}
