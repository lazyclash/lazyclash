package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func serveConfigReadback(a *App, body string) {
	previous := a.HTTP.Transport
	a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet && r.URL.Path == "/configs" {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		return previous.RoundTrip(r)
	})}
}

// The settings are probed again after validation and after stopping the
// service. Port zero lets unrelated HTTP clients reuse our released TCP
// ports during that gap. Stay below the default Linux and macOS ephemeral
// ranges and give concurrent test processes independent starting points.
var settingsPortStart = rand.Uint32()
var settingsPortOffset atomic.Uint32

func applyFixtureSettings(t *testing.T, ctx context.Context, a *App, plan RuntimeSettingsPlan) {
	t.Helper()
	_, err := a.ApplyRuntimeSettings(ctx, plan)
	testutil.NoError(t, err)
}

func availableSettings(t *testing.T) RuntimeSettings {
	t.Helper()
	return RuntimeSettings{
		AccessRules:    mihomo.AccessRules{LANAllowedIPs: mihomo.DefaultLANAllowedIPs},
		MixedPort:      availableTCPUDPPort(t, "127.0.0.1"),
		ControllerPort: availableTCPUDPPort(t, "127.0.0.1"),
	}
}

func availableTCPUDPPort(t *testing.T, host string) int {
	t.Helper()
	for range 64 {
		const span = 1 << 14
		port := span + int((settingsPortStart+settingsPortOffset.Add(1))%span)
		addr := net.JoinHostPort(host, fmt.Sprint(port))
		tcp, err := net.Listen("tcp", addr)
		if errors.Is(err, syscall.EADDRINUSE) {
			continue
		}
		testutil.NoError(t, err)
		udp, err := net.ListenPacket("udp", addr)
		if err != nil {
			tcp.Close()
			if errors.Is(err, syscall.EADDRINUSE) {
				continue
			}
			t.Fatal(err)
		}
		defer tcp.Close()
		defer udp.Close()
		return port
	}
	t.Fatalf("could not find a free TCP and UDP port on %q", host)
	return 0
}

func TestRuntimeSettingsPreserveAppliedConfigurationAndSources(t *testing.T) {
	a, svc := installedApp(t)
	source := fixtureFile(t, "custom.yaml", []byte("mode: rule\nproxy-groups: [{name: custom, type: select, proxies: [DIRECT, REJECT]}]\nrules: ['MATCH,custom']\n"))
	testutil.NoError(t, addTestSubscription(t.Context(), a, "custom", source))
	testutil.NoError(t, a.Apply(t.Context(), "custom"))
	write(t, source, []byte("mode: direct\nrules: ['MATCH,REJECT']\n"))
	testutil.NoError(t, a.Refresh(t.Context(), "custom"))
	before, old, err := a.load()
	testutil.NoError(t, err)
	oldConfig := read(t, filepath.Join(a.Home, "installation", old, "config.yaml"))
	snapshotPath := savedSourcePath(t, a, "custom")
	rawSource := read(t, snapshotPath)
	libraryPath := filepath.Join(a.Home, "profiles.json")
	libraryBefore := read(t, libraryPath)
	proposed := availableSettings(t)
	proposed.installationID = before.ID
	plan, err := a.PrepareRuntimeSettings(t.Context(), proposed)
	testutil.NoError(t, err)
	public, _ := json.Marshal(plan)
	if strings.Contains(string(public), before.Secret) || plan.Active || !plan.Changed || plan.AppliedProfile != before.Applied {
		t.Fatal("invalid or credential-bearing settings plan")
	}
	result, err := a.ApplyRuntimeSettings(t.Context(), plan)
	if err != nil || result.Settings != proposed || result.Restarted || !result.Changed {
		t.Fatalf("settings apply failed: %+v %v", result, err)
	}
	after, current, err := a.load()
	if err != nil || current == old || manifestSettings(after) != proposed || after.Secret != before.Secret || after.ID != before.ID || after.Applied != before.Applied || after.BinarySHA != before.BinarySHA {
		t.Fatal("settings lost installation identity, credentials or profile", err)
	}
	var previous, next map[string]any
	if yaml.Unmarshal(oldConfig, &previous) != nil || yaml.Unmarshal(read(t, filepath.Join(a.Home, "installation", current, "config.yaml")), &next) != nil {
		t.Fatal("cannot inspect generated YAML")
	}
	for _, key := range []string{"mixed-port", "external-controller"} {
		delete(previous, key)
		delete(next, key)
	}
	if !reflect.DeepEqual(previous, next) || string(read(t, snapshotPath)) != string(rawSource) || string(read(t, libraryPath)) != string(libraryBefore) || len(svc.actions) != 0 || svc.installs != 1 || svc.active {
		t.Fatal("changing ports modified routing, raw source or the stopped service")
	}
	settings, err := a.GetRuntimeSettings(t.Context())
	if err != nil || settings != proposed {
		t.Fatal("saved runtime settings not returned", err)
	}
	snapshot, err := a.Snapshot(t.Context())
	if err != nil || snapshot.MixedPort != proposed.MixedPort || snapshot.Controller != after.Controller {
		t.Fatalf("overview snapshot confused configured proxy and controller endpoints: %+v %v", snapshot, err)
	}
	testutil.NoError(t, a.DeactivateProfile(t.Context(), ""))
	settings, err = a.GetRuntimeSettings(t.Context())
	if err != nil || settings != proposed {
		t.Fatal("applying another profile reset runtime ports", err)
	}
}

func TestSaveRuntimeSettingsEditUsesOneCandidateAndRechecksWarnings(t *testing.T) {
	ctx := t.Context()
	a, svc := installedApp(t)
	original, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	validations := 0
	a.Validate = func(context.Context, string, string, string) error { validations++; return nil }
	plan, result, err := a.SaveRuntimeSettingsEdit(ctx, original, original)
	if err != nil || plan.Changed || result != nil || validations != 0 {
		t.Fatal("unchanged edit attempted a write", err)
	}
	next := original
	next.MixedPort = availableSettings(t).MixedPort
	plan, result, err = a.SaveRuntimeSettingsEdit(ctx, original, next)
	if err != nil || !plan.Changed || len(plan.Warnings()) != 0 || result == nil || !result.Changed || result.Settings != next || validations != 1 {
		t.Fatal("ordinary save did not consume the checked candidate exactly once", err)
	}
	if _, result, err := a.SaveRuntimeSettingsEdit(ctx, original, original); err == nil || result != nil || validations != 1 {
		t.Fatal("superseded listener draft reached validation")
	}
	before, err := installationTree(filepath.Join(a.Home, "installation"))
	testutil.NoError(t, err)
	off := next
	off.MixedPort = 0
	plan, result, err = a.SaveRuntimeSettingsEdit(ctx, next, off)
	if err != nil || result != nil || !reflect.DeepEqual(plan.Warnings(), []SettingsWarning{WarnLastListener}) || validations != 2 {
		t.Fatal("closing the last listener skipped review", err)
	}
	after, err := installationTree(filepath.Join(a.Home, "installation"))
	testutil.NoError(t, err)
	if !maps.Equal(before, after) || len(svc.actions) != 0 {
		t.Fatal("review changed files or started the service")
	}
	confirmed, err := a.ApplyRuntimeSettings(ctx, plan)
	if err != nil || !confirmed.Changed || confirmed.Settings.MixedPort != 0 || validations != 3 {
		t.Fatal("approval did not revalidate the reviewed edit", err)
	}
}

func TestSaveRuntimeSettingsEditCancellationWhileValidatingDoesNotCommit(t *testing.T) {
	a, svc := runningApp(t)
	current, err := a.GetRuntimeSettings(t.Context())
	testutil.NoError(t, err)
	next := current
	next.MixedPort = availableSettings(t).MixedPort
	before, err := installationTree(filepath.Join(a.Home, "installation"))
	testutil.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a.Validate = func(context.Context, string, string, string) error {
		cancel()
		return nil // The core can report success after the user pressed Escape.
	}
	_, result, err := a.SaveRuntimeSettingsEdit(ctx, current, next)
	if !errors.Is(err, context.Canceled) || result != nil {
		t.Fatal("cancelled check advanced to commit", err)
	}
	after, err := installationTree(filepath.Join(a.Home, "installation"))
	testutil.NoError(t, err)
	if !maps.Equal(before, after) || len(svc.actions) != 0 {
		t.Fatal("cancelled save changed the installation or service")
	}
}

func TestSaveRuntimeSettingsEditChecksProcessAndNewRestartRequirement(t *testing.T) {
	for _, change := range []string{"replace-process", "replace-geodata"} {
		t.Run(change, func(t *testing.T) {
			a, svc := installedApp(t)
			pid := 10
			a.Service = monitorService{Services: svc, inspect: func(context.Context) (service.Status, error) {
				return service.Status{Active: true, State: "active", PID: pid}, nil
			}}
			current, err := a.GetRuntimeSettings(t.Context())
			testutil.NoError(t, err)
			next := current
			next.MixedPort = availableSettings(t).MixedPort
			a.Validate = func(_ context.Context, _, _, data string) error {
				if change == "replace-process" {
					pid++
					return nil
				}
				return os.WriteFile(filepath.Join(data, "GeoSite.dat"), []byte("new data"), 0600)
			}
			before, err := installationTree(filepath.Join(a.Home, "installation"))
			testutil.NoError(t, err)
			plan, result, err := a.SaveRuntimeSettingsEdit(t.Context(), current, next)
			if change == "replace-process" {
				if err == nil || result == nil || result.Changed {
					t.Fatal("service changed during validation without aborting the commit", err)
				}
			} else if err != nil || result != nil || !plan.RestartRequired {
				t.Fatal("validation discovered a restart but did not return the plan for review", err)
			}
			after, err := installationTree(filepath.Join(a.Home, "installation"))
			testutil.NoError(t, err)
			if len(svc.actions) != 0 || !maps.Equal(before, after) {
				t.Fatal("unreviewed edit changed installation or service")
			}
		})
	}
}

func TestSaveRuntimeSettingsEditRechecksFilesAndPortsBeforeCommit(t *testing.T) {
	for _, change := range []string{"binary", "port"} {
		t.Run(change, func(t *testing.T) {
			a, svc := installedApp(t)
			current, err := a.GetRuntimeSettings(t.Context())
			testutil.NoError(t, err)
			next := current
			next.MixedPort = availableSettings(t).MixedPort
			generation := filepath.Join(a.Home, "installation", "current")
			before, err := os.Readlink(generation)
			testutil.NoError(t, err)
			validated := false
			a.Validate = func(_ context.Context, _, _, _ string) error {
				validated = true
				if change == "binary" {
					bin, _, _ := a.paths()
					return os.WriteFile(bin, []byte("replaced during validation"), 0700)
				}
				held, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", next.MixedPort))
				testutil.NoError(t, err)
				t.Cleanup(func() { held.Close() })
				return nil
			}
			_, result, err := a.SaveRuntimeSettingsEdit(t.Context(), current, next)
			if !validated || err == nil || result != nil && result.Changed {
				t.Fatal("accepted a change during validation", err)
			}
			if after, err := os.Readlink(generation); err != nil || after != before || len(svc.actions) != 0 {
				t.Fatal("failed edit replaced the generation or disturbed the service", err)
			}
		})
	}
}

func TestRuntimeSettingsNoopDoesNotValidateWriteOrRestart(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(fmt.Sprint(active), func(t *testing.T) {
			a, svc := installedApp(t)
			svc.active = active
			validations := 0
			a.Validate = func(context.Context, string, string, string) error { validations++; return nil }
			before, _ := installationTree(filepath.Join(a.Home, "installation"))
			settings, err := a.GetRuntimeSettings(t.Context())
			testutil.NoError(t, err)
			plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
			if err != nil || plan.Changed {
				t.Fatal("same settings were not treated as a no-op", err)
			}
			result, err := a.ApplyRuntimeSettings(t.Context(), plan)
			after, _ := installationTree(filepath.Join(a.Home, "installation"))
			if err != nil || result.Changed || result.Restarted || !maps.Equal(before, after) || validations != 0 || len(svc.actions) != 0 {
				t.Fatal("no-op changed installation or service", err)
			}
		})
	}
}

func TestRuntimeSettingsValidationConflictsAndOwnershipDoNotMutate(t *testing.T) {
	for _, mode := range []string{"range", "same", "tcp-mixed", "udp-mixed", "tcp-controller", "foreign-unit", "modified-config"} {
		t.Run(mode, func(t *testing.T) {
			a, svc := runningApp(t)
			next := availableSettings(t)
			switch mode {
			case "range":
				next.MixedPort = 65536
			case "same":
				next.ControllerPort = next.MixedPort
			case "tcp-mixed", "tcp-controller":
				port := next.MixedPort
				if mode == "tcp-controller" {
					port = next.ControllerPort
				}
				l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
				testutil.NoError(t, err)
				defer l.Close()
			case "udp-mixed":
				l, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", next.MixedPort))
				testutil.NoError(t, err)
				defer l.Close()
			case "foreign-unit":
				svc.verifyErr = errors.New("unit belongs to another installation")
			case "modified-config":
				_, current, _ := a.load()
				write(t, filepath.Join(a.Home, "installation", current, "config.yaml"), []byte("user: configuration\n"))
			}
			before, _ := installationTree(filepath.Join(a.Home, "installation"))
			if _, err := a.PrepareRuntimeSettings(t.Context(), next); err == nil {
				t.Fatal("unsafe port settings accepted")
			}
			after, _ := installationTree(filepath.Join(a.Home, "installation"))
			if !maps.Equal(before, after) || len(svc.actions) != 0 || !svc.active {
				t.Fatal("preflight changed files or stopped a service")
			}
		})
	}
}

// Verify runs between loading the generation and computing the review guard.
// Even semantically harmless replacements must invalidate the bytes reviewed.
func TestRuntimeSettingsRejectChangesDuringReview(t *testing.T) {
	for _, name := range []string{"config.yaml", "manifest.json"} {
		t.Run(name, func(t *testing.T) {
			a, svc := installedApp(t)
			ctx := t.Context()
			current, err := a.GetRuntimeSettings(ctx)
			testutil.NoError(t, err)
			path := filepath.Join(a.Home, "installation", "current", name)
			changed := append(read(t, path), '\n')
			a.Service = replacingService{svc, func() { write(t, path, changed) }}
			plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, current)
			failure, ok := errors.AsType[*diag.Error](err)
			if !ok || failure.Code != "diagnostic.settings.generationCheckChanged" || plan.guard != "" || len(svc.actions) != 0 || !bytes.Equal(read(t, path), changed) {
				t.Fatalf("changed generation accepted or overwritten, guard issued=%v actions=%v err=%v", plan.guard != "", svc.actions, err)
			}
		})
	}
}

func TestRuntimeSettingsPlanRejectsMutationOtherHomeAndChangedProcess(t *testing.T) {
	for _, mode := range []string{"mutated", "other-home", "process", "active-state", "generation"} {
		t.Run(mode, func(t *testing.T) {
			a, svc := installedApp(t)
			var pid atomic.Int64
			pid.Store(10)
			a.Service = monitorService{Services: svc, inspect: func(context.Context) (service.Status, error) {
				return service.Status{Active: svc.active, State: map[bool]string{true: "active", false: "inactive"}[svc.active], PID: int(pid.Load())}, nil
			}}
			plan, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t))
			testutil.NoError(t, err)
			switch mode {
			case "mutated":
				plan.Proposed.MixedPort = availableSettings(t).MixedPort
			case "other-home":
				a, svc = installedApp(t)
			case "process":
				pid.Store(20)
			case "active-state":
				svc.active = true
			case "generation":
				applyFixtureProfile(t, a, "test")
			}
			before, _ := installationTree(filepath.Join(a.Home, "installation"))
			if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err == nil {
				t.Fatal("stale or changed plan was applied")
			}
			after, _ := installationTree(filepath.Join(a.Home, "installation"))
			if !maps.Equal(before, after) || len(svc.actions) != 0 {
				t.Fatal("rejected plan changed installation or service")
			}
		})
	}
}

func TestActiveRuntimeSettingsSwapOwnedPortsWithoutStoppingForeignUDP(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprint(conflict), func(t *testing.T) {
			a, svc := installedApp(t)
			initial := availableSettings(t)
			plan, err := a.PrepareRuntimeSettings(t.Context(), initial)
			testutil.NoError(t, err)
			applyFixtureSettings(t, t.Context(), a, plan)
			mixedTCP, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", initial.MixedPort))
			testutil.NoError(t, err)
			defer mixedTCP.Close()
			mixedUDP, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", initial.MixedPort))
			testutil.NoError(t, err)
			defer mixedUDP.Close()
			controllerTCP, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", initial.ControllerPort))
			testutil.NoError(t, err)
			defer controllerTCP.Close()
			svc.active = true
			next := initial
			next.installationID = plan.Current.installationID
			next.MixedPort, next.ControllerPort = initial.ControllerPort, initial.MixedPort
			serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, next.MixedPort))
			if conflict {
				foreign, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", initial.ControllerPort))
				testutil.NoError(t, err)
				defer foreign.Close()
				if _, err := a.PrepareRuntimeSettings(t.Context(), next); err == nil || !strings.Contains(err.Error(), "udp") {
					t.Fatal("foreign UDP listener was not rejected before stopping", err)
				}
				if len(svc.actions) != 0 || !svc.active {
					t.Fatal("UDP conflict stopped the managed service")
				}
				return
			}
			plan, err = a.PrepareRuntimeSettings(t.Context(), next)
			if err != nil {
				t.Fatal("owned active endpoints blocked a safe swap", err)
			}
			svc.actionHook = func(_ context.Context, action string) error {
				if action == "stop" {
					_ = mixedTCP.Close()
					_ = mixedUDP.Close()
					_ = controllerTCP.Close()
				}
				return nil
			}
			if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err != nil {
				t.Fatal("safe active swap failed", err)
			}
			actual, err := a.GetRuntimeSettings(t.Context())
			if err != nil || actual != next || !svc.active {
				t.Fatal("swapped settings not committed", err)
			}
		})
	}
}

func TestRuntimeSettingsRecheckProcessAfterEngineValidation(t *testing.T) {
	a, svc := installedApp(t)
	var pid atomic.Int64
	pid.Store(10)
	a.Service = monitorService{Services: svc, inspect: func(context.Context) (service.Status, error) {
		return service.Status{Active: true, State: "active", PID: int(pid.Load())}, nil
	}}
	validations := 0
	a.Validate = func(context.Context, string, string, string) error {
		validations++
		if validations == 2 {
			pid.Store(20)
		}
		return nil
	}
	plan, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t))
	testutil.NoError(t, err)
	before, _ := installationTree(filepath.Join(a.Home, "installation"))
	if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal("process replacement during validation was not rejected", err)
	}
	after, _ := installationTree(filepath.Join(a.Home, "installation"))
	if !maps.Equal(before, after) || len(svc.actions) != 0 {
		t.Fatal("changed process was stopped or staged files were retained")
	}
}

func TestActiveRuntimeSettingsRestartAndFailureRecovery(t *testing.T) {
	for _, mode := range []string{"success", "restart-failure", "cancel-stop", "cancel-restart", "recovery-failure", "post-stop-conflict"} {
		t.Run(mode, func(t *testing.T) {
			a, svc := runningApp(t)
			before, old, _ := a.load()
			proposed := availableSettings(t)
			proposed.installationID = before.ID
			serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, proposed.MixedPort))
			plan, err := a.PrepareRuntimeSettings(t.Context(), proposed)
			testutil.NoError(t, err)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			restarts := 0
			var intruder net.Listener
			defer func() {
				if intruder != nil {
					intruder.Close()
				}
			}()
			svc.actionHook = func(actionCtx context.Context, action string) error {
				if action == "stop" && mode == "cancel-stop" {
					svc.active = false
					cancel()
					return context.Canceled
				}
				if action == "stop" && mode == "post-stop-conflict" {
					var err error
					intruder, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", proposed.MixedPort))
					return err
				}
				if action == "restart" {
					restarts++
					if mode == "recovery-failure" || mode == "restart-failure" && restarts == 1 {
						return errors.New("service restart fixture failure")
					}
					if mode == "cancel-restart" && restarts == 1 {
						cancel()
						return context.Canceled
					}
				}
				return actionCtx.Err()
			}
			result, err := a.ApplyRuntimeSettings(ctx, plan)
			after, current, loadErr := a.load()
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if mode == "success" {
				if err != nil || !result.Restarted || !svc.active || current == old || manifestSettings(after) != proposed || !reflect.DeepEqual(svc.actions, []string{"stop", "restart"}) {
					t.Fatalf("bad running transition: %+v %v %v", result, svc.actions, err)
				}
				return
			}
			if err == nil || current != old || manifestSettings(after) != manifestSettings(before) || after.Secret != before.Secret {
				t.Fatalf("failed settings did not restore old state: %v", err)
			}
			if strings.HasPrefix(mode, "cancel-") && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation was lost", err)
			}
			if mode == "recovery-failure" {
				journal := read(t, filepath.Join(a.Home, "apply-pending.json"))
				var p pending
				if json.Unmarshal(journal, &p) != nil {
					t.Fatal("recovery journal missing")
				}
				if _, err := os.Stat(filepath.Join(a.Home, "installation", p.New)); err != nil {
					t.Fatal("failed recovery deleted its staged generation")
				}
				svc.actionHook = nil
				if _, err := a.Snapshot(t.Context()); err != nil || !svc.active {
					t.Fatal("later recovery failed", err)
				}
			} else if !svc.active {
				t.Fatal("original running state was not recovered")
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestDisablingProxyPortRequiresExplicitZeroFromRunningCore(t *testing.T) {
	for _, tc := range []struct {
		body    string
		applied bool
	}{
		{`{"mixed-port":0}`, true}, {`{"mixed-port":7897}`, false},
		{`{}`, false}, {`{"mixed-port":null}`, false}, {`{"mixed-port":"0"}`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			a, svc := installedApp(t)
			initial, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t))
			testutil.NoError(t, err)
			applyFixtureSettings(t, t.Context(), a, initial)
			svc.active = true
			before, old, err := a.load()
			if err != nil || before.Port == 0 {
				t.Fatal("expected enabled mixed listener", err)
			}
			patches := 0
			previous := a.HTTP.Transport
			var observed map[string]json.RawMessage
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/configs" {
					return previous.RoundTrip(r)
				}
				target, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
				if err != nil || target != old {
					t.Fatal("candidate was published before listener verification", target, err)
				}
				switch r.Method {
				case http.MethodPatch:
					patches++
					testutil.NoError(t, json.NewDecoder(r.Body).Decode(&observed))
					if patches == 1 {
						// Simulate Mihomo accepting the PATCH without opening/closing the
						// requested port. All other reported settings are accurate.
						delete(observed, "mixed-port")
						testutil.NoError(t, json.Unmarshal([]byte(tc.body), &observed))
					}
				case http.MethodGet:
				default:
					t.Fatal("unexpected config request", r.Method)
				}
				body, _ := json.Marshal(observed)
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
			})}
			next := manifestSettings(before)
			next.SetProxyPort(ProxyMixed, uint16(before.Port), false)
			plan, err := a.PrepareRuntimeSettingsEdit(t.Context(), manifestSettings(before), next)
			testutil.NoError(t, err)
			result, err := a.ApplyRuntimeSettings(t.Context(), plan)
			if result.HotApplied != tc.applied || result.Restarted || len(svc.actions) != 0 {
				t.Fatal("unexpected listener apply method", result, svc.actions)
			}
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
			if !tc.applied && (patches != 2 || string(observed["mixed-port"]) != fmt.Sprint(before.Port)) {
				t.Fatal("previous live listeners were not restored", patches, string(observed["mixed-port"]))
			}
			after, current, loadErr := a.load()
			if loadErr != nil || !svc.active || (err == nil) != tc.applied {
				t.Fatalf("apply: %v, load: %v, active: %v", err, loadErr, svc.active)
			}
			if !tc.applied {
				if current != old || after.Port != before.Port || after.PausedPorts != before.PausedPorts || !strings.Contains(err.Error(), "did not confirm mixed-port = 0") {
					t.Fatal("expected rollback for unconfirmed core response", err)
				}
				return
			}
			var cfg map[string]any
			if current == old || after.Port != 0 || int(after.PausedPorts.Mixed) != before.Port || yaml.Unmarshal(read(t, filepath.Join(a.Home, "installation", current, "config.yaml")), &cfg) != nil || cfg["mixed-port"] != 0 {
				t.Fatal("new effective configuration did not explicitly disable the mixed listener")
			}
		})
	}
}

func TestRunningProxyPortSwapReleasesListenersBeforeRebinding(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	chosen := availableSettings(t)
	chosen.HTTPPort, chosen.ControllerPort = chosen.ControllerPort, 0
	initial, err := a.PrepareRuntimeSettings(ctx, chosen)
	testutil.NoError(t, err)
	if _, err = a.ApplyRuntimeSettings(ctx, initial); err != nil {
		t.Fatal(err)
	}

	svc.active = true
	next := chosen
	next.HTTPPort, next.MixedPort = chosen.MixedPort, chosen.HTTPPort
	var observed map[string]any
	var patches [][2]int
	previous := a.HTTP.Transport
	a.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/configs" {
			return previous.RoundTrip(req)
		}
		if req.Method == http.MethodPatch {
			testutil.NoError(t, json.NewDecoder(req.Body).Decode(&observed))
			patches = append(patches, [2]int{int(observed["mixed-port"].(float64)), int(observed["port"].(float64))})
		}
		data, _ := json.Marshal(observed)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data))), Request: req}, nil
	})}
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, chosen, next)
	testutil.NoError(t, err)
	result, err := a.ApplyRuntimeSettings(ctx, plan)
	if err != nil || !result.HotApplied || result.Restarted || len(svc.actions) != 0 {
		t.Fatal("proxy swap", result, svc.actions, err)
	}
	if !reflect.DeepEqual(patches, [][2]int{{0, 0}, {next.MixedPort, next.HTTPPort}}) {
		t.Fatal("unexpected listener sequence", patches)
	}
}

func TestSettingsKeepHiddenPortsOutOfChangesAndPreserveTheirValues(t *testing.T) {
	for _, tc := range []struct {
		platform              string
		wantRedir, wantTProxy int
	}{
		{"windows", 8210, 8211}, {"darwin", 0, 8211}, {"linux", 0, 0}, {"", 0, 0},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			installed := mihomo.ListenerOptions{CoreOS: tc.platform, RedirPort: 8210, TProxyPort: 8211}
			draft := RuntimeSettings{ListenerOptions: mihomo.ListenerOptions{CoreOS: "linux", HTTPPort: 80}}
			draft.preserveHiddenPorts(RuntimeSettings{ListenerOptions: installed})
			if draft.CoreOS != tc.platform || draft.RedirPort != tc.wantRedir || draft.TProxyPort != tc.wantTProxy {
				t.Fatalf("draft changed hidden ports: %+v", draft.ListenerOptions)
			}
			changes := changedProxyPorts(manifest{Listeners: installed}, manifest{Listeners: draft.ListenerOptions})
			_, redirChanged := changes["redir-port"]
			_, tproxyChanged := changes["tproxy-port"]
			if changes["port"] != 80 || redirChanged != (tc.wantRedir == 0) || tproxyChanged != (tc.wantTProxy == 0) {
				t.Fatalf("incorrect port changes: %v", changes)
			}
			raw, err := mihomo.EffectiveListeners(mihomo.BuildOptions{
				Base: []byte(mihomo.DefaultProfile), Controller: "127.0.0.1:9097", Secret: "fixture", Listeners: draft.ListenerOptions,
			})
			var cfg map[string]any
			if err != nil || yaml.Unmarshal(raw, &cfg) != nil || cfg["redir-port"] != tc.wantRedir || cfg["tproxy-port"] != tc.wantTProxy {
				t.Fatal("generated YAML lost hidden port values or omitted explicit zero", err)
			}
		})
	}
}

func TestGuardedSettingsRecoveryPreservesLaterUserChanges(t *testing.T) {
	for _, changed := range []string{"none", "old-config", "new-config", "new-manifest", "new-file", "binary", "unit"} {
		t.Run(changed, func(t *testing.T) {
			a, svc := installedApp(t)
			m, old, _ := a.load()
			plan, checked, err := a.prepareRuntimeSettingsLocked(t.Context(), nil, availableSettings(t), nil)
			testutil.NoError(t, err)
			defer checked.geo.Close()
			m.Port = plan.Proposed.MixedPort
			m.Controller = net.JoinHostPort(plan.ControllerHost, fmt.Sprint(plan.Proposed.ControllerPort))
			next, err := a.writeGeneration(filepath.Join(a.Home, "installation"), m, checked.config)
			testutil.NoError(t, err)
			oldGuard, _ := a.generationGuard(old)
			newGuard, _ := a.generationGuard(next)
			testutil.NoError(t, a.SaveTerminalDefault(t.Context(), false, true))
			p := pending{Old: old, New: next, Active: true, OldGuard: oldGuard, NewGuard: newGuard}
			raw, _ := json.Marshal(p)
			testutil.NoError(t, store.Replace(filepath.Join(a.Home, "apply-pending.json"), raw, nil, 0600))
			testutil.NoError(t, store.Switch(filepath.Join(a.Home, "installation", "current"), next, old))
			switch changed {
			case "old-config":
				write(t, filepath.Join(a.Home, "installation", old, "config.yaml"), []byte("user: old\n"))
			case "new-config":
				write(t, filepath.Join(a.Home, "installation", next, "config.yaml"), []byte("user: new\n"))
			case "new-manifest":
				path := filepath.Join(a.Home, "installation", next, "manifest.json")
				write(t, path, append(read(t, path), ' '))
			case "new-file":
				write(t, filepath.Join(a.Home, "installation", next, "notes"), []byte("keep me"))
			case "binary":
				write(t, filepath.Join(a.Home, "installation", "mihomo"), []byte("user binary"))
			case "unit":
				svc.verifyErr = errors.New("unit changed")
			}
			before, _ := installationTree(filepath.Join(a.Home, "installation"))
			_, err = a.Snapshot(t.Context())
			if changed == "none" {
				if err != nil || !svc.active {
					t.Fatal("interrupted settings did not recover", err)
				}
				_, target, _ := a.load()
				prefs, prefErr := a.ReadPreferences(t.Context())
				if prefErr != nil || !prefs.TerminalDefault {
					t.Fatal("runtime recovery changed terminal default", prefErr)
				}
				if target != old {
					t.Fatal("recovery did not restore old pointer")
				}
				assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
				return
			}
			if err == nil {
				t.Fatal("changed recovery generation accepted")
			}
			after, _ := installationTree(filepath.Join(a.Home, "installation"))
			if !maps.Equal(before, after) || len(svc.actions) != 0 {
				t.Fatal("recovery changed user files or service")
			}
			if _, err := os.Stat(filepath.Join(a.Home, "apply-pending.json")); err != nil {
				t.Fatal("recovery journal was lost")
			}
		})
	}
}

func TestFailedRuntimeSettingsKeepModifiedNewGenerationAndRecoveryJournal(t *testing.T) {
	for _, change := range []string{"config", "extra-file", "unit"} {
		t.Run(change, func(t *testing.T) {
			a, svc := runningApp(t)
			_, old, _ := a.load()
			plan, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t))
			testutil.NoError(t, err)
			svc.actionHook = func(_ context.Context, action string) error {
				if action != "restart" {
					return nil
				}
				target, err := os.Readlink(filepath.Join(a.Home, "installation", "current"))
				if err != nil {
					return err
				}
				switch change {
				case "config":
					write(t, filepath.Join(a.Home, "installation", target, "config.yaml"), []byte("user: changed during deployment\n"))
				case "extra-file":
					write(t, filepath.Join(a.Home, "installation", target, "keep"), []byte("user notes"))
				case "unit":
					svc.verifyErr = errors.New("unit changed during deployment")
				}
				return errors.New("fixture failed startup")
			}
			if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err == nil {
				t.Fatal("failed startup reported success")
			}
			var p pending
			if json.Unmarshal(read(t, filepath.Join(a.Home, "apply-pending.json")), &p) != nil || p.Old != old {
				t.Fatal("journal was not retained")
			}
			if _, err := os.Stat(filepath.Join(a.Home, "installation", p.New)); err != nil {
				t.Fatal("rollback deleted modified generation", err)
			}
			target, _ := os.Readlink(filepath.Join(a.Home, "installation", "current"))
			if target != p.New || !reflect.DeepEqual(svc.actions, []string{"stop", "restart"}) {
				t.Fatal("unsafe recovery moved changed pointer or acted on changed service")
			}
		})
	}
}

func TestRuntimeSettingsEngineValidationFailureLeavesFilesAndServiceUntouched(t *testing.T) {
	a, svc := runningApp(t)
	before, _ := installationTree(filepath.Join(a.Home, "installation"))
	a.Validate = func(context.Context, string, string, string) error {
		return errors.New("engine rejected proposed configuration")
	}
	if _, err := a.PrepareRuntimeSettings(t.Context(), availableSettings(t)); err == nil {
		t.Fatal("engine failure accepted")
	}
	after, _ := installationTree(filepath.Join(a.Home, "installation"))
	if !maps.Equal(before, after) || len(svc.actions) != 0 {
		t.Fatal("engine preflight failure touched current state")
	}
}

func TestTerminalDefaultIsIndependentOfPortsAndPreservesOtherEdits(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	rules := proxy.BypassRules{CommonBypass: "office.test", TerminalBypass: "build.test", SystemBypass: "desktop.test"}
	testutil.NoError(t, a.SaveBypassRules(ctx, proxy.BypassRules{}, rules))
	_, before, err := a.load()
	testutil.NoError(t, err)
	svc.verifyErr = errors.New("runtime ownership unavailable")
	a.Validate = func(context.Context, string, string, string) error {
		t.Fatal("default-only save attempted core validation")
		return nil
	}
	testutil.NoError(t, a.SaveTerminalDefault(ctx, false, true))
	if err := a.SaveTerminalDefault(ctx, false, true); err == nil {
		t.Fatal("accepted a stale default")
	}
	testutil.NoError(t, a.SaveTerminalDefault(ctx, false, false))
	prefs, err := a.ReadPreferences(ctx)
	if err != nil || !prefs.TerminalDefault || prefs.BypassRules != rules {
		t.Fatal("no-op or stale save changed preferences", err)
	}
	testutil.NoError(t, a.SaveTerminalDefault(ctx, true, false))
	_, after, err := a.load()
	testutil.NoError(t, err)
	prefs, err = a.ReadPreferences(ctx)
	if err != nil || prefs.TerminalDefault || prefs.BypassRules != rules || before != after || len(svc.actions) != 0 {
		t.Fatal("default-only save changed runtime or unrelated settings", err)
	}
	assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
}

func (a *App) PrepareRuntimeSettings(ctx context.Context, proposed RuntimeSettings) (RuntimeSettingsPlan, error) {
	return a.prepareRuntimeSettings(ctx, nil, proposed, nil)
}
