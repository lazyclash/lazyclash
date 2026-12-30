package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata/geotest"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

type tunService struct {
	*fakeService
	policy, unauthorized bool
	policyHook           func(bool) error
	fail                 string
	events               []string
	scope                service.Scope
}

func (s *tunService) ServiceScope() service.Scope { return s.scope }

type testNetwork struct{ *tunService }

func (n testNetwork) VerifyAuthorization() error {
	if n.unauthorized {
		return errors.New("not authorized")
	}
	return nil
}
func (n testNetwork) event(event string) error {
	n.events = append(n.events, event)
	if n.fail == event {
		n.fail = ""
		return errors.New("injected " + event)
	}
	if n.policyHook != nil && (event == "check" && !n.active || event == "prepare" || event == "withdraw") {
		return n.policyHook(event != "withdraw")
	}
	return nil
}

func (n testNetwork) Check(context.Context) error                             { return n.event("check") }
func (n testNetwork) Prepare(context.Context) error                           { return n.event("prepare") }
func (testNetwork) Lock(context.Context, int, string, mihomo.TUNConfig) error { return nil }
func (testNetwork) Unlock()                                                   {}
func (n testNetwork) Commit(context.Context, int, mihomo.TUNConfig) error {
	if err := n.event("commit"); err != nil {
		return err
	}
	n.policy = true
	return nil
}

func (n testNetwork) Active(context.Context, int, mihomo.TUNConfig) (bool, error) {
	return n.policy, nil
}
func (n testNetwork) Withdraw(context.Context) error {
	if err := n.event("withdraw"); err != nil {
		return err
	}
	n.policy = false
	return nil
}

func (n testNetwork) Release(context.Context) error               { n.policy = false; return n.event("release") }
func (n testNetwork) Cleanup(ctx context.Context, _ string) error { return n.Release(ctx) }

func attachTUN(t *testing.T, a *App, base *fakeService) *tunService {
	t.Helper()
	s := &tunService{fakeService: base, scope: service.System}
	a.Service = s
	a.tunNetwork = func(id, op string, _ bool) (tunControl, error) { return testNetwork{s}, nil }
	previous := a.HTTP.Transport
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/configs" {
			return previous.RoundTrip(r)
		}
		if r.Method == http.MethodPut || r.Method == http.MethodPatch {
			if err := (testNetwork{s}).event("reload"); err != nil {
				return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
			}
			return &http.Response{StatusCode: 204, Body: http.NoBody, Request: r}, nil
		}
		_, config, _ := a.paths()
		applied, err := mihomo.ReadAppliedConfig(read(t, config), "", mihomo.GeneralSettings{})
		if err != nil {
			return nil, err
		}
		body := `{"mode":"rule","tun":{"enable":false}}`
		if applied.TUN {
			body = `{"mode":"rule","tun":{"enable":true}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	return s
}

func TestTUNTransactionPreservesStoppedIntentAndProfilePolicy(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	testutil.NoError(t, a.SetTUN(t.Context(), true))
	m, _, err := a.load()
	if err != nil || !m.TUN || s.policy || s.active || len(s.actions) != 0 {
		t.Fatalf("stopped TUN intent lost: %+v %+v %v", m, s, err)
	}
	applyFixtureProfile(t, a, "test")
	_, cfg, _ := a.paths()
	if applied, err := mihomo.ReadAppliedConfig(read(t, cfg), "", mihomo.GeneralSettings{}); err != nil || !applied.TUN {
		t.Fatalf("apply lost TUN: %v %v", applied.TUN, err)
	}
	if _, err := a.PrepareRuntimeSettings(t.Context(), RuntimeSettings{MixedPort: 17997, ControllerPort: 19097}); err != nil {
		t.Fatal(err)
	}
	testutil.NoError(t, a.SetTUN(t.Context(), false))
	if s.policy || s.active {
		t.Fatal("TUN disable did not clear policy without starting")
	}
}

func TestTUNPreflightRefusalPreservesProxy(t *testing.T) {
	for _, failure := range []string{"authorization", "check"} {
		t.Run(failure, func(t *testing.T) {
			a, base := installedApp(t)
			s := attachTUN(t, a, base)
			s.scope, s.active = service.User, true
			s.unauthorized, s.fail = failure == "authorization", failure
			_, old, _ := a.load()
			a.Validate = func(context.Context, string, string, string) error {
				t.Fatal("refused a TUN change after preparing a generation")
				return nil
			}
			if err := a.SetTUN(t.Context(), true); err == nil {
				t.Fatal("unexpected TUN authorization or network ownership")
			}
			want := []string{"check"}
			if s.unauthorized {
				want = nil
			}
			m, current, err := a.load()
			if err != nil || old != current || m.TUN || !s.active || len(s.actions) != 0 || !reflect.DeepEqual(s.events, want) {
				t.Fatalf("failed preflight changed the running proxy: %v %v", s.events, err)
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestTUNHotSwitchNeverTouchesCoreManager(t *testing.T) {
	for _, scope := range []service.Scope{service.User, service.System} {
		t.Run(string(scope), func(t *testing.T) {
			a, base := installedApp(t)
			s := attachTUN(t, a, base)
			s.scope = scope
			s.active = true
			for _, enabled := range []bool{true, true, false, false} {
				testutil.NoError(t, a.SetTUN(t.Context(), enabled))
				if s.policy != enabled || !s.active || len(s.actions) != 0 {
					t.Fatalf("routing or process changed unexpectedly: %+v", s)
				}
			}
			want := []string{"check", "prepare", "reload", "commit", "withdraw", "reload", "release"}
			if !reflect.DeepEqual(s.events, want) {
				t.Fatalf("events %v, want %v", s.events, want)
			}
		})
	}
}

func TestTUNSwitchChoosesAPIFromEffectiveConfigAndReadsBackBothDirections(t *testing.T) {
	const patch, reload, readback = "PATCH /configs", "PUT /configs?force=true", "GET /configs"
	for _, tc := range []struct {
		name, request string
		hijack        []string
		ipv6Route     bool
	}{
		{"switch-only", patch, []string{}, true},
		{"internal-dns", reload, []string{"any:53"}, true},
		{"without-ipv6-route", reload, []string{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, base := installedApp(t)
			s := attachTUN(t, a, base)
			a.tunIPv6Available = func(context.Context) bool { return tc.ipv6Route }
			testutil.NoError(t, editProfileOverrides(t, a, "", []byte("dns: {enable: false}\ntun: {dns-mode: native}\n")))
			saveTestTUNSettings(t, a, mihomo.TUNSettings{Device: "TestLink", DNSMode: "disabled", DNSHijack: &tc.hijack})
			_, path, _ := a.paths()
			ordinary := read(t, path)
			var calls []string
			transport := a.HTTP.Transport
			a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/configs" {
					calls = append(calls, r.Method+" "+r.URL.RequestURI())
					if r.Method == http.MethodPut {
						var body struct{ Payload string }
						testutil.NoError(t, json.NewDecoder(r.Body).Decode(&body))
						if body.Payload != string(read(t, path)) {
							t.Fatal("reload payload and published configuration differ")
						}
					}
				}
				return transport.RoundTrip(r)
			})
			s.active = true
			testutil.NoError(t, a.SetTUN(t.Context(), true))
			testutil.NoError(t, a.SetTUN(t.Context(), false))
			if !reflect.DeepEqual(calls, []string{tc.request, readback, tc.request, readback}) {
				t.Fatalf("controller calls %v", calls)
			}
			if len(s.actions) != 0 || !bytes.Equal(ordinary, read(t, path)) {
				t.Fatal("toggle changed service state or left a modified DNS or address policy")
			}
		})
	}
}

func TestTUNRecoveryRejectsReversedTransitionBeforeStop(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	_, previous, err := a.load()
	testutil.NoError(t, err)
	testutil.NoError(t, a.SetTUN(t.Context(), true))
	_, current, err := a.load()
	testutil.NoError(t, err)
	oldGuard, err := a.generationGuard(previous)
	testutil.NoError(t, err)
	newGuard, err := a.generationGuard(current)
	testutil.NoError(t, err)
	raw, err := json.Marshal(pending{
		Old: previous, New: current, OldGuard: oldGuard, NewGuard: newGuard,
		HotReload: true, TUNChange: &tunTransition{Operation: tun.NewOperation(), Old: true, New: false},
	})
	testutil.NoError(t, err)
	write(t, filepath.Join(a.Home, "apply-pending.json"), raw)
	s.active = true
	if err := a.recover(t.Context()); err == nil {
		t.Fatal("accepted a journal with reversed policies")
	}
	if s.policy || !s.active || len(s.actions) != 0 || !bytes.Equal(raw, read(t, filepath.Join(a.Home, "apply-pending.json"))) {
		t.Fatal("invalid journal changed service or recovery state")
	}
}

func TestTUNTransactionRollsBackNetworkAndGeneration(t *testing.T) {
	for _, failure := range []string{"prepare", "reload", "commit", "withdraw", "release", "cancel"} {
		t.Run(failure, func(t *testing.T) {
			a, base := installedApp(t)
			s := attachTUN(t, a, base)
			s.active = true
			initial := failure == "withdraw" || failure == "release"
			if initial {
				testutil.NoError(t, a.SetTUN(t.Context(), true))
			}
			_, old, _ := a.load()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s.fail = failure
			if failure == "cancel" {
				s.policyHook = func(enabled bool) error {
					if enabled {
						cancel()
						return ctx.Err()
					}
					return nil
				}
			}
			err := a.SetTUN(ctx, !initial)
			m, current, loadErr := a.load()
			if err == nil || loadErr != nil || current != old || m.TUN != initial || s.policy != initial || !s.active || len(s.actions) != 0 {
				t.Fatalf("rollback lost old runtime: %v %v events=%v actions=%v", err, loadErr, s.events, s.actions)
			}
			if failure == "prepare" || failure == "cancel" {
				if !reflect.DeepEqual(s.events, []string{"check", "prepare"}) {
					t.Fatalf("failed preparation touched the controller: %v", s.events)
				}
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestTUNInterruptedRecoveryHonorsStop(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	m, old, _ := a.load()
	_, config, _ := a.paths()
	m.TUN = true
	raw, err := a.tunConfig(t.Context(), &m, read(t, config))
	testutil.NoError(t, err)
	m.TUN = true
	next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, raw)
	testutil.NoError(t, err)
	oldGuard, _ := a.generationGuard(old)
	newGuard, _ := a.generationGuard(next)
	p := pending{Old: old, New: next, Active: true, OldGuard: oldGuard, NewGuard: newGuard, HotReload: true, TUNChange: &tunTransition{Operation: tun.NewOperation(), New: true}}
	encoded, _ := json.Marshal(p)
	testutil.NoError(t, os.WriteFile(filepath.Join(a.Home, "apply-pending.json"), encoded, 0600))
	testutil.NoError(t, store.Switch(filepath.Join(a.Home, "installation", "current"), next, old))
	s.policy = true
	s.active = true
	testutil.NoError(t, a.rememberStop())
	testutil.NoError(t, a.recover(t.Context()))
	m, current, err := a.load()
	if err != nil || current != old || m.TUN || s.policy || s.active || !reflect.DeepEqual(s.actions, []string{"stop"}) {
		t.Fatalf("recovery ignored Stop: %v %+v %+v", err, m, s)
	}
}

func TestBootReadinessWaitsForCoreStackInitialization(t *testing.T) {
	for _, ready := range []bool{true, false} {
		a, _ := runningApp(t)
		reads := 0
		a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
			body := `{"version":"v1.19.33"}`
			if r.URL.Path == "/configs" {
				reads++
				body = `{"mode":"rule","tun":{"enable":false}}`
				if ready && reads >= 2 {
					body = `{"mode":"rule","tun":{"enable":false,"inet4-address":["198.18.0.1/30"]}}`
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
		})}
		ctx, cancel := context.WithTimeout(t.Context(), 350*time.Millisecond)
		m, _, err := a.load()
		testutil.NoError(t, err)
		m.TUN = true
		err = a.waitBootAPI(ctx, m, 12345)
		cancel()
		if (err == nil) != ready || reads < 2 {
			t.Fatalf("TUN stack was reported ready prematurely: %v reads=%d ready=%v", err, reads, ready)
		}
	}
}

// Exercise the real post-link/unlink SyncDir error, not just a failure to write
// a file. Only the fixture directory loses read access; its children and the
// installation/current symlink remain accessible.
func TestTUNApplyJournalDirectorySyncFailure(t *testing.T) {
	for _, phase := range []string{"create", "remove"} {
		t.Run(phase, func(t *testing.T) {
			a, base := installedApp(t)
			s := attachTUN(t, a, base)
			_, old, err := a.load()
			testutil.NoError(t, err)
			denySync := func() error {
				testutil.NoError(t, os.Chmod(a.Home, 0300))
				t.Cleanup(func() { _ = os.Chmod(a.Home, 0700) })
				if err := store.SyncDir(a.Home); !errors.Is(err, os.ErrPermission) {
					t.Skip("cannot deny directory sync on this filesystem or as this user")
				}
				return nil
			}
			if phase == "create" {
				a.Validate = func(context.Context, string, string, string) error { return denySync() }
			} else {
				s.policyHook = func(bool) error { return denySync() }
			}
			err = a.SetTUN(t.Context(), true)
			if !errors.Is(err, os.ErrPermission) {
				t.Fatalf("expected journal sync failure, got %v", err)
			}
			testutil.NoError(t, os.Chmod(a.Home, 0700))
			journal := filepath.Join(a.Home, "apply-pending.json")
			if phase == "create" {
				var p pending
				testutil.NoError(t, json.Unmarshal(read(t, journal), &p))
				if s.policy || len(s.actions) != 0 || p.Old != old || p.TUNChange == nil {
					t.Fatal("unexpected service change or journal")
				}
				if err := a.recover(t.Context()); err != nil {
					t.Fatalf("could not recover after journal publication: %v", err)
				}
			}
			assertMissing(t, journal)
			m, target, err := a.load()
			wantNew := phase == "remove"
			if err != nil || (target != old) != wantNew || m.TUN != wantNew || s.policy || s.active {
				t.Fatalf("after %s sync failure: target=%q policy=%v TUN=%v active=%v err=%v", phase, target, s.policy, m.TUN, s.active, err)
			}
		})
	}
}

func TestTUNPreservesChangedJournalOnCommit(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	journal := filepath.Join(a.Home, "apply-pending.json")
	var changed []byte
	s.policyHook = func(enabled bool) error {
		if enabled {
			changed = append(read(t, journal), '\n')
			write(t, journal, changed)
		}
		return nil
	}
	if err := a.SetTUN(t.Context(), true); err == nil {
		t.Fatal("accepted a changed journal")
	}
	if !bytes.Equal(read(t, journal), changed) {
		t.Fatal("modified another writer's journal")
	}
	if err := a.recover(t.Context()); err != nil {
		t.Fatalf("lost a guarded generation: %v", err)
	}
}

func TestTUNForStartRejectsAnUnexpectedlyRunningCore(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		a, base := installedApp(t)
		s := attachTUN(t, a, base)
		if !enabled {
			testutil.NoError(t, a.SetTUN(t.Context(), true))
		}
		_, original, err := a.load()
		testutil.NoError(t, err)
		s.active = true
		s.policyHook = func(bool) error {
			t.Fatal("attempted to change a newly started core")
			return nil
		}
		if err := a.SetObservedTUN(t.Context(), enabled, TUNReview{Scope: "host", Generation: original}); err == nil || !strings.Contains(err.Error(), "no longer stopped") {
			t.Fatalf("expected a request to review the TUN scope, got %v", err)
		}
		m, current, err := a.load()
		if err != nil || current != original || m.TUN == enabled || s.policy || len(s.actions) != 0 || !s.active {
			t.Fatalf("saving a stopped policy changed the running instance: %v actions=%v", err, s.actions)
		}
	}
}

func TestObservedTUNChecksReviewedIdentityBeforeActivation(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	s.scope, s.active = service.User, true
	m, generation, err := a.load()
	testutil.NoError(t, err)
	status, err := s.Inspect(t.Context())
	testutil.NoError(t, err)
	review := TUNReview{Scope: "host", Generation: generation, Authorized: true, Running: true, Source: processIdentity(m.ID, status).config(generation)}
	for _, change := range []string{"scope", "generation", "instance", "pid", "start", "grant", "repair"} {
		stale := review
		switch change {
		case "grant":
			stale.Authorized = false
		case "repair":
			stale.NeedsRepair = true
		case "scope":
			stale.Scope = "uid"
		case "generation":
			stale.Generation += "x"
		case "instance":
			stale.Source.Installation += "x"
		case "pid":
			stale.Source.PID++
		case "start":
			stale.Source.Started++
		}
		if err := a.SetObservedTUN(t.Context(), true, stale); err == nil || len(s.events) != 0 {
			t.Fatal("accepted stale "+change, err)
		}
	}
	if err := a.SetObservedTUN(t.Context(), true, review); err != nil || !s.policy {
		t.Fatal(err)
	}
}

func TestTUNAutomaticFamilyOnActivation(t *testing.T) {
	for _, running := range []bool{false, true} {
		ctx := t.Context()
		a, base := installedApp(t)
		s := attachTUN(t, a, base)
		s.active = running
		upstream, workerOnly := false, false
		a.tunIPv6Available = func(context.Context) bool { return upstream }
		a.tunNetwork = func(_, _ string, only bool) (tunControl, error) {
			workerOnly = only
			return testNetwork{s}, nil
		}
		for _, only := range []bool{true, false} {
			upstream = !only
			testutil.NoError(t, a.SetTUN(ctx, true))
			m, _, err := a.loadCurrent()
			testutil.NoError(t, err)
			if !m.TUN || m.tunIPv4Only != only || workerOnly != only || s.policy != running {
				t.Fatalf("running=%t, expected IPv4 only=%t, config=%t worker=%t policy=%t", running, only, m.tunIPv4Only, workerOnly, s.policy)
			}
			if appliedConfigFields(t, a)["ipv6"] != true || m.CoreSettings.IPv6 != "on" {
				t.Fatal("TUN overwrote global IPv6")
			}
			stored, err := json.Marshal(m)
			testutil.NoError(t, err)
			if bytes.Contains(stored, []byte("tun_ipv4_only")) {
				t.Fatal("network observation persisted as a preference")
			}
			upstream = only
			if !running {
				applyFixtureProfile(t, a, "auto-ipv4")
				plan, err := a.PrepareRuntimeSettings(ctx, availableSettings(t))
				testutil.NoError(t, err)
				applyFixtureSettings(t, ctx, a, plan)
			}
			testutil.NoError(t, a.SetTUN(ctx, true))
			m, _, err = a.loadCurrent()
			testutil.NoError(t, err)
			if m.tunIPv4Only != only || workerOnly != only {
				t.Fatal("an unrelated rebuild or status check changed the family")
			}
			testutil.NoError(t, a.SetTUN(ctx, false))
			if s.active != running || s.policy || appliedConfigFields(t, a)["ipv6"] != true {
				t.Fatal("TUN shutdown changed the core or did not withdraw the policy")
			}
		}
	}
}

func TestTUNReloadUsesPreparedDeviceAfterNetworkChange(t *testing.T) {
	for _, initialIPv6 := range []bool{true, false} {
		a, base := installedApp(t)
		attachTUN(t, a, base)
		ctx := t.Context()
		a.tunIPv6Available = func(context.Context) bool { return initialIPv6 }
		testutil.NoError(t, a.SetTUN(ctx, true))
		m, deployed, err := a.loadCurrent()
		testutil.NoError(t, err)
		a.tunIPv6Available = func(context.Context) bool { t.Fatal("probed through a live TUN"); return false }
		preparedOnly := !m.tunIPv4Only
		a.tunDeviceFamily = func(string) (bool, bool) { return preparedOnly, true }
		var requests int
		a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodPut || r.URL.Path != "/configs" {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			var body struct{ Payload string }
			testutil.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			applied, err := mihomo.ReadAppliedConfig([]byte(body.Payload), "", mihomo.GeneralSettings{})
			testutil.NoError(t, err)
			if !applied.TUN || applied.TUNIPv4Only != preparedOnly || applied.General.IPv6 != "on" {
				t.Fatalf("reload did not match the prepared device, original IPv6=%t", initialIPv6)
			}
			requests++
			return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody, Request: r}, nil
		})
		client := a.client(m, 0)
		_, err = client.ApplyPayload(ctx, deployed.raw)
		testutil.NoError(t, err)
		_, err = client.Reload(ctx)
		testutil.NoError(t, err)
		if requests != 2 {
			t.Fatalf("sent %d reload requests", requests)
		}
		_, after, err := a.loadCurrent()
		testutil.NoError(t, err)
		if after.target != deployed.target || !bytes.Equal(after.raw, deployed.raw) {
			t.Fatal("edited an immutable generation on restart")
		}
	}
}

func TestTUNGlobalIPv6ChangeReloadsAndRollsBack(t *testing.T) {
	for _, fail := range []bool{false, true} {
		a, base := installedApp(t)
		s := attachTUN(t, a, base)
		ctx := t.Context()
		a.tunIPv6Available = func(context.Context) bool { return true }
		testutil.NoError(t, a.SetTUN(ctx, true))
		s.active, s.policy = true, true
		_, original, err := a.load()
		testutil.NoError(t, err)
		if fail {
			s.fail = "reload"
		}
		err = a.SetCoreSetting(ctx, "ipv6", "off")
		if (err != nil) != fail {
			t.Fatalf("reload result: %v", err)
		}
		m, target, err := a.load()
		testutil.NoError(t, err)
		if !m.TUN || m.tunIPv4Only == fail || (original == target) != fail || !s.active ||
			len(s.actions) != 0 {
			t.Fatalf("inconsistent reload: failure=%t actions=%v", fail, s.actions)
		}
		assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	}
}

func TestTUNIPv6ReviewFollowsDeviceAndGeneration(t *testing.T) {
	a, base := installedApp(t)
	s := attachTUN(t, a, base)
	ctx := t.Context()
	upstream := true
	a.tunIPv6Available = func(context.Context) bool { return upstream }
	testutil.NoError(t, a.SetCoreSetting(ctx, "ipv6", "off"))
	testutil.NoError(t, a.SetTUN(ctx, true))
	s.active, s.policy = true, true
	_, original, err := a.load()
	testutil.NoError(t, err)
	// A native address-family change can reload in place. A simultaneous
	// GEO replacement still requires confirmation bound to the entire edit.
	_, _, data := a.paths()
	live := filepath.Join(data, "GeoSite.dat")
	before := geotest.GeoSite()
	write(t, live, before)
	replacement := bytes.ReplaceAll(before, []byte("example.com"), []byte("example.org"))
	updated := replacement
	a.Validate = func(ctx context.Context, _, _, dir string) error {
		return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), updated, 0600)
	}
	if err := a.SetCoreSetting(ctx, "ipv6", "on"); err == nil {
		t.Fatal("a stale switch bypassed restart confirmation")
	}
	edit := CoreSettingsEdit{Generation: original, IPv6: "on"}
	review, err := a.SaveCoreSettings(ctx, edit, nil)
	testutil.NoError(t, err)
	if review == nil || !bytes.Equal(read(t, live), before) || !s.active || len(s.actions) != 0 {
		t.Fatal("preview did not preserve the running core and GEO data")
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
	for _, invalid := range []CoreSettingsEdit{
		{Generation: original, IPv6: "on", DNS: &mihomo.DNSOverride{}},
		{Generation: original, IPv6: "on", KeepAlive: &mihomo.KeepAliveSettings{}},
		{Generation: original, IPv6: "off"},
		{Generation: "changed", IPv6: "on"},
	} {
		if _, err := a.SaveCoreSettings(ctx, invalid, review); err == nil {
			t.Fatal("accepted a review for a different edit")
		}
	}
	upstream = false
	if _, err := a.SaveCoreSettings(ctx, edit, review); err == nil {
		t.Fatal("accepted a review after the required address family changed")
	}
	if _, target, err := a.load(); err != nil || original != target || len(s.actions) != 0 {
		t.Fatal("an obsolete review changed the service or configuration", err)
	}
	updated = before
	if _, err := a.SaveCoreSettings(ctx, edit, review); err == nil {
		t.Fatal("accepted a restart review for a hot reload")
	}
	// Both the existing and the proposed interface are now IPv4-only.
	review, err = a.SaveCoreSettings(ctx, edit, nil)
	testutil.NoError(t, err)
	m, target, err := a.load()
	testutil.NoError(t, err)
	if review != nil || original == target || m.CoreSettings.IPv6 != "on" || !m.tunIPv4Only || len(s.actions) != 0 {
		t.Fatal("a safe reload was blocked or restarted the core")
	}
	// Confirm a new edit whose GEO candidate really requires a restart.
	updated = replacement
	edit = CoreSettingsEdit{Generation: target, IPv6: "off"}
	review, err = a.SaveCoreSettings(ctx, edit, nil)
	testutil.NoError(t, err)
	if review == nil || !bytes.Equal(read(t, live), before) || len(s.actions) != 0 {
		t.Fatal("GEO replacement was not held for confirmation")
	}
	next, err := a.SaveCoreSettings(ctx, edit, review)
	testutil.NoError(t, err)
	m, current, err := a.load()
	testutil.NoError(t, err)
	if next != nil || current == target || !m.TUN || m.CoreSettings.IPv6 != "off" || !m.tunIPv4Only ||
		!s.active || !reflect.DeepEqual(s.actions, []string{"stop", "restart"}) || !bytes.Equal(read(t, live), replacement) {
		t.Fatalf("confirmed restart did not publish the full edit: actions=%v", s.actions)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}
