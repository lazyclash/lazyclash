package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service"
)

// Slow reads must not consume time needed to check ownership again. The
// configuration read is independent of the proxy directory and its metadata.
func TestSnapshotSlowController(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	for _, test := range []struct {
		path  string
		phase error
	}{
		{"/version", snapshotController},
		{"/proxies", snapshotDirectory},
		{"/configs", snapshotConfig},
	} {
		path := test.path
		t.Run(path[1:], func(t *testing.T) {
			a, svc := runningApp(t)
			inspections := 0
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
				inspections++
				return svc.Inspect(ctx)
			}}
			a.HTTP = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case path:
					<-r.Context().Done()
					return nil, r.Context().Err()
				case "/version":
					time.Sleep(4200 * time.Millisecond)
					return proxyTestResponse(r, `{"version":"v1.19.33"}`), nil
				case "/proxies":
					if path == "/version" {
						t.Error("requested proxies after the version read exhausted the deadline")
					}
					return proxyTestResponse(r, `{"proxies":{"item":{"type":"Direct"}}}`), nil
				case "/configs":
					return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":false}}`), nil
				default:
					t.Fatalf("unexpected request %s", r.URL.Path)
					return nil, nil
				}
			})}
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
				defer cancel()
				s, err := a.Snapshot(ctx)
				if err != nil || ctx.Err() != nil || !s.Installed || !s.Service.Active || inspections != 2 {
					t.Fatalf("lost service observation: inspections=%d active=%t err=%v parent=%v", inspections, s.Service.Active, err, ctx.Err())
				}
				if path != "/configs" {
					assertSnapshotDeadline(t, s.APIDiagnostic, test.phase)
					if s.Proxies != nil || s.Mode.Actual != "rule" || s.TUNActual == nil {
						t.Fatalf("directory timeout affected configuration: api=%v mode=%+v tun=%v", s.APIDiagnostic, s.Mode, s.TUNActual)
					}
					return
				}
				assertSnapshotDeadline(t, s.Mode.ErrorDiagnostic, test.phase)
				if len(s.Proxies) != 1 || s.APIError != "" || s.TUNActual != nil || s.TerminalPort != 0 {
					t.Fatalf("incomplete configuration: api=%v mode=%+v proxies=%d tun=%v port=%d", s.APIDiagnostic, s.Mode, len(s.Proxies), s.TUNActual, s.TerminalPort)
				}
			})
		})
	}
}

func TestSnapshotDeadlineIdentifiesFailedPhase(t *testing.T) {
	t.Setenv("XDG_CURRENT_DESKTOP", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, phase := range []error{snapshotInstance, snapshotService, snapshotProxy} {
		t.Run(phase.Error(), func(t *testing.T) {
			a, svc := runningApp(t)
			switch phase {
			case snapshotInstance:
				unlock, err := a.lockHome(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
			case snapshotService:
				a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
					<-ctx.Done()
					return service.Status{}, ctx.Err()
				}}
			case snapshotProxy:
				serveConfigReadback(a, `{"mode":"rule","tun":{"enable":false},"mixed-port":18789}`)
				a.ProbeProxy = func(ctx context.Context, _ int) error {
					<-ctx.Done()
					return ctx.Err()
				}
			}
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
				defer cancel()
				s, err := a.Snapshot(ctx)
				assertSnapshotDeadline(t, err, phase)
				if s.Installed {
					t.Fatalf("published an incomplete snapshot after %s", phase)
				}
			})
		})
	}
}

func assertSnapshotDeadline(t *testing.T, err, phase error) {
	t.Helper()
	var d *diag.Error
	if !errors.Is(err, context.DeadlineExceeded) || !errors.As(err, &d) ||
		d.Code != "diagnostic.snapshot.timeout" || len(d.Args) != 2 || d.Args[1] != phase {
		t.Fatalf("expected timeout while %s, got %v", phase, err)
	}
}

func TestSnapshotDeadlinePreservesOtherFailures(t *testing.T) {
	joined := errors.Join(context.DeadlineExceeded, errors.New("recovery failed"))
	for _, err := range []error{nil, context.Canceled, joined} {
		if got := snapshotReadError(err, snapshotInstance); got != err {
			t.Fatalf("%v replaced with %v", err, got)
		}
	}
}
