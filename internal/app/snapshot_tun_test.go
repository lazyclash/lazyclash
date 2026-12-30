package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service/tun"
)

func TestSnapshotTUNRoutingFailureLeavesActualUnknown(t *testing.T) {
	a, svc := runningApp(t)
	attachTUN(t, a, svc)
	failure := errors.New("route query failed")
	a.tunNetwork = func(_, _ string, _ bool) (tunControl, error) { return nil, failure }
	serveConfigReadback(a, `{"mode":"rule","tun":{"enable":true}}`)
	s, err := a.Snapshot(t.Context())
	if err != nil || s.Mode.Actual != "rule" || s.TUNActual != nil || !errors.Is(s.TUNDiagnostic, failure) || s.TUNError == "" {
		t.Fatalf("route error became a known state: actual=%v diagnostic=%v err=%v", s.TUNActual, s.TUNDiagnostic, err)
	}
}

func TestSnapshotTUNRequiresConfigsAndRouting(t *testing.T) {
	for _, tc := range []struct {
		name, fail, configs string
		observed, on        bool
	}{
		{"ready", "", `{"mode":"rule","tun":{"enable":false}}`, true, false},
		{"version unavailable", "/version", `{"mode":"rule","tun":{"enable":true}}`, true, true},
		{"proxies unavailable", "/proxies", `{"mode":"rule","tun":{"enable":false}}`, true, false},
		{"orphaned listener", "", `{"mode":"rule","tun":{"enable":true}}`, true, false},
		{"configs unavailable", "/configs", "", false, false},
		{"tun absent", "", `{"mode":"rule"}`, false, false},
		{"tun invalid", "", `{"mode":"rule","tun":{"enable":"no"}}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := runningApp(t)
			network := attachTUN(t, a, svc)
			network.policy = tc.on
			reads := 0
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/configs" {
					reads++
				}
				if r.URL.Path == tc.fail {
					return nil, errors.New("unavailable")
				}
				switch r.URL.Path {
				case "/version":
					return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
				case "/proxies":
					return proxyTestResponse(r, `{"proxies":{}}`), nil
				case "/configs":
					return proxyTestResponse(r, tc.configs), nil
				default:
					t.Fatalf("unexpected request: %s", r.URL.Path)
					return nil, nil
				}
			})}
			s, err := a.Snapshot(t.Context())
			if err != nil || reads != 1 || (s.TUNActual != nil) != tc.observed || tc.observed && *s.TUNActual != tc.on {
				t.Fatalf("reads=%d actual=%v err=%v", reads, s.TUNActual, err)
			}
			wantAPIError := tc.fail == "/version" || tc.fail == "/proxies"
			if (s.APIError != "") != wantAPIError || (s.Mode.Error == "") != tc.observed || (s.TUNError != "") != (tc.observed && tc.on != s.TUN || tc.name == "orphaned listener") {
				t.Fatalf("diagnostics: api=%q mode=%q tun=%q", s.APIError, s.Mode.Error, s.TUNError)
			}
		})
	}
}

func TestColdTUNFailureDoesNotRetainPeerOrControllerText(t *testing.T) {
	a := &App{Home: t.TempDir()}
	path := filepath.Join(a.Home, "tun-status.json")
	for _, tc := range []struct {
		failure error
		code    string
	}{
		{diag.New("diagnostic.tun.dns", "untrusted-content"), "diagnostic.tun.restoreDNS"},
		{diag.New("diagnostic.tun.ruleInUse", "untrusted-content"), "diagnostic.tun.restoreConflict"},
		{diag.New("diagnostic.tun.missingDevice", "untrusted-content"), "diagnostic.tun.restoreDevice"},
		{errors.New("untrusted-content"), "diagnostic.tun.restoreFailed"},
	} {
		if err := a.saveTUNFailure(42, "target", tc.failure); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(b), "untrusted-content") {
			t.Fatalf("unsafe failure record: %v", err)
		}
		var f tunFailure
		var diagnostic *diag.Error
		if err = json.Unmarshal(b, &f); err != nil || f.PID != 42 || f.Generation != "target" || !errors.As(f.diagnostic(), &diagnostic) || diagnostic.Code != tc.code {
			t.Fatalf("failure did not retain a localizable reason: %v %v", err, f)
		}
	}
	if err := a.saveTUNFailure(42, "target", &tun.OccupiedError{Owner: tun.Owner{PID: 1234}}); err != nil {
		t.Fatal(err)
	}
	assertMissing(t, path)
	if strings.Contains((tunFailure{Reason: "untrusted-content"}).diagnostic().Error(), "untrusted-content") {
		t.Fatal("displayed untrusted text from status file")
	}
}

func TestTUNActivationFailureUsesOnlyMatchingVerifiedDevice(t *testing.T) {
	a, _ := installedApp(t)
	saveTestTUNSettings(t, a, mihomo.TUNSettings{Device: "TakenByVPN"})
	m, generation, err := a.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.saveTUNFailure(42, generation, diag.New("diagnostic.tun.deviceConflict", "untrusted-content")); err != nil {
		t.Fatal(err)
	}
	if a.activationFailure(43, generation, m) != nil || a.activationFailure(42, "another", m) != nil {
		t.Fatal("replayed an unrelated TUN activation failure")
	}
	got := a.activationFailure(42, generation, m)
	var d *diag.Error
	if !errors.As(got, &d) || d.Code != "diagnostic.tun.deviceConflict" ||
		!strings.Contains(got.Error(), "TakenByVPN") || strings.Contains(got.Error(), "untrusted") {
		t.Fatalf("unexpected activation error: %v", got)
	}
	m.SHA = "wrong"
	if err := a.activationFailure(42, generation, m); !errors.As(err, &d) || d.Code != "diagnostic.tun.restoreConflict" {
		t.Fatalf("trusted unverified config: %v", err)
	}
}
