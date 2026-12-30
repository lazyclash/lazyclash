package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestDNSProbeIPv4(t *testing.T) {
	for _, tc := range []struct {
		err            error
		status, answer string
	}{
		{nil, "ok", "192.0.2.1, 192.0.2.2"}, {context.DeadlineExceeded, "timeout", ""}, {&net.DNSError{IsTimeout: true}, "timeout", ""}, {&net.DNSError{IsNotFound: true}, "empty", ""}, {errors.New("private"), "failed", ""},
	} {
		result := probeIPv4(t.Context(), "example.test", func(_ context.Context, network, host string) ([]netip.Addr, error) {
			if network != "ip4" || host != "example.test." {
				t.Fatal(network, host)
			}
			return []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("::ffff:192.0.2.1"), netip.MustParseAddr("192.0.2.2")}, tc.err
		})
		if result.Status != tc.status || result.Answer != tc.answer || result.Elapsed < 0 {
			t.Fatal(result)
		}
	}
	if sys, core := (&App{}).ProbeDNSIPv4(t.Context(), "invalid..", ConfigSource{}); sys.Status != "failed" || core.Status != "skipped" {
		t.Fatal(sys, core)
	}
}

func TestDNSProbePreservesSingleLabelHosts(t *testing.T) {
	for _, name := range []string{"localhost", "intranet-gateway"} {
		result := probeIPv4(t.Context(), name, func(_ context.Context, network, host string) ([]netip.Addr, error) {
			if network != "ip4" || host != name {
				t.Fatalf("system lookup for %q used %q %q", name, network, host)
			}
			return []netip.Addr{netip.MustParseAddr("::ffff:192.0.2.39")}, nil
		})
		if result.Status != "ok" || result.Answer != "192.0.2.39" {
			t.Fatal(result)
		}
	}
}

func TestDNSInterfaces(t *testing.T) {
	if len(DNSInterfaces(0)) != 0 {
		t.Fatal("missing process")
	}
	links := []net.Interface{{Name: "down"}, {Name: "lo", Flags: net.FlagUp | net.FlagLoopback}}
	for _, name := range []string{"wg0", "office-tun", "eth0", "bad#", "eth0"} {
		links = append(links, net.Interface{Name: name, Flags: net.FlagUp})
	}
	if got := dnsInterfaceNames(links, "office-tun"); !slices.Equal(got, []string{"eth0", "wg0"}) {
		t.Fatal(got)
	}
}

type dnsProbeNetwork struct {
	testNetwork
	verifyErr error
}

func (n *dnsProbeNetwork) Active(context.Context, int, mihomo.TUNConfig) (bool, error) {
	return n.policy, n.verifyErr
}

func TestDNSProbeRechecksRoutesAfterQuery(t *testing.T) {
	for _, tc := range []struct{ scenario, status, answer string }{
		{"active", "ok", "192.0.2.99"},
		{"route lost", "discarded", ""},
		{"verification error", "discarded", ""},
		{"query failed", "failed", ""},
		{"query failed after route loss", "discarded", ""},
		{"canceled", "discarded", ""},
		{"PID reused", "discarded", ""},
		{"reloaded", "discarded", ""},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			a, svc := runningApp(t)
			m, generation, err := a.load()
			testutil.NoError(t, err)
			status := service.Status{Active: true, PID: 42, StartTimestampMonotonic: 3}
			source := processIdentity(m.ID, status).config(generation)
			a.Service = monitorService{Services: svc, inspect: func(context.Context) (service.Status, error) { return status, nil }}
			network := &dnsProbeNetwork{testNetwork: testNetwork{&tunService{fakeService: svc, policy: true}}}
			a.tunNetwork = func(string, string, bool) (tunControl, error) { return network, nil }
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			queries := 0
			a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet {
					t.Fatal("non-read request")
				}
				switch r.URL.RequestURI() {
				case "/configs":
					return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":true,"auto-route":true,"inet4-address":["198.19.33.1/30"]}}`), nil
				case "/dns/query?name=localhost&type=INVALID":
					return proxyTestResponse(r, "{}"), nil
				case "/dns/query?name=host.example&type=A":
					queries++
					switch tc.scenario {
					case "route lost":
						network.policy = false
					case "verification error":
						network.verifyErr = errors.New("cannot verify routes")
					case "query failed", "query failed after route loss":
						network.policy = tc.scenario == "query failed"
						return nil, errors.New("query failed")
					case "canceled":
						cancel()
					case "PID reused":
						status.StartTimestampMonotonic++
					case "reloaded":
						testutil.NoError(t, a.locked(r.Context(), a.invalidateControllerReadsLocked))
					}
					return proxyTestResponse(r, `{"Question":[{"Name":"host.example.","Qtype":1,"Qclass":1}],"Status":0,"Answer":[{"type":1,"data":"192.0.2.99"}]}`), nil
				default:
					t.Fatalf("unexpected controller operation %s", r.URL.RequestURI())
					return nil, nil
				}
			})
			_, got := a.probeDNSIPv4(ctx, "host.example", source, func(context.Context, string, string) ([]netip.Addr, error) {
				return nil, nil
			})
			if queries != 1 || got.Status != tc.status || got.Answer != tc.answer || got.Status == "discarded" && got.Elapsed != 0 {
				t.Fatalf("queries=%d result=%+v", queries, got)
			}
		})
	}
}

func TestDNSProbeCompletion(t *testing.T) {
	for _, tc := range []struct {
		scenario, system, core string
		requests               int
	}{
		{"fast", "ok", "ok", 1},
		{"slow system", "ok", "ok", 1},
		{"late route loss", "ok", "discarded", 1},
		{"late restart", "ok", "discarded", 1},
		{"late generation", "ok", "discarded", 1},
		{"late reload", "ok", "discarded", 1},
		{"late cancel", "ok", "discarded", 1},
		{"configuration timeout", "ok", "skipped", 0},
		{"confirmation timeout", "ok", "skipped", 0},
		{"query timeout", "ok", "timeout", 1},
		{"system timeout", "timeout", "ok", 1},
		{"slow cancellation", "timeout", "ok", 1},
		{"system only", "timeout", "skipped", 0},
		{"both time out", "timeout", "timeout", 1},
		{"readback timeout", "ok", "discarded", 1},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			a, svc := runningApp(t)
			m, generation, err := a.load()
			testutil.NoError(t, err)
			status := service.Status{Active: true, PID: 42, StartTimestampMonotonic: 3}
			source := processIdentity(m.ID, status).config(generation)
			network := testNetwork{&tunService{fakeService: svc, policy: true}}
			a.tunNetwork = func(string, string, bool) (tunControl, error) { return network, nil }
			queries := 0
			a.Service = monitorService{Services: svc, inspect: func(ctx context.Context) (service.Status, error) {
				if (tc.scenario == "readback timeout" || tc.scenario == "late cancel") && queries > 0 {
					<-ctx.Done()
					return service.Status{}, ctx.Err()
				}
				return status, nil
			}}
			a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				switch r.URL.RequestURI() {
				case "/configs":
					if tc.scenario != "configuration timeout" {
						return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":true,"auto-route":true,"inet4-address":["198.19.33.1/30"]}}`), nil
					}
				case "/dns/query?name=localhost&type=INVALID":
					if tc.scenario != "confirmation timeout" {
						return proxyTestResponse(r, "{}"), nil
					}
				case "/dns/query?name=host.example&type=A":
					queries++
					if tc.scenario != "query timeout" && tc.scenario != "both time out" {
						return proxyTestResponse(r, `{"Question":[{"Name":"host.example.","Qtype":1,"Qclass":1}],"Status":0,"Answer":[{"type":1,"data":"192.0.2.99"}]}`), nil
					}
				default:
					t.Errorf("unexpected controller operation %s", r.URL.RequestURI())
					return nil, errors.New("unexpected request")
				}
				<-r.Context().Done()
				return nil, r.Context().Err()
			})
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				release, lookupDone := make(chan struct{}), make(chan struct{})
				lookup := func(ctx context.Context, network, name string) ([]netip.Addr, error) {
					defer close(lookupDone)
					if network != "ip4" || name != "host.example." {
						t.Errorf("unexpected system lookup %s %s", network, name)
					}
					if tc.scenario == "slow cancellation" || tc.scenario == "system only" {
						// A system resolver can take time to return after cancellation.
						time.Sleep(4 * time.Second)
						return nil, ctx.Err()
					}
					if tc.scenario == "system timeout" || tc.scenario == "both time out" {
						<-ctx.Done()
						return nil, ctx.Err()
					}
					if tc.scenario != "fast" {
						<-release
					}
					return []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil
				}
				if tc.scenario == "system only" {
					source = ConfigSource{}
				}
				start := time.Now()
				var system, core DNSProbeResult
				done := make(chan struct{})
				go func() {
					defer close(done)
					system, core = a.probeDNSIPv4(ctx, "host.example", source, lookup)
				}()
				// Let both reads reach their first blocking point. In the late-change
				// cases only the system lookup is still outstanding.
				synctest.Wait()
				switch tc.scenario {
				case "slow system":
					time.Sleep(2 * time.Second)
				case "late route loss":
					network.policy = false
				case "late restart":
					status.StartTimestampMonotonic++
				case "late generation":
					dir := filepath.Join(a.Home, "installation")
					_, deployed, err := a.loadCurrent()
					testutil.NoError(t, err)
					next, err := a.writeGeneration(dir, m, deployed.raw)
					testutil.NoError(t, err)
					testutil.NoError(t, store.Switch(filepath.Join(dir, "current"), next, generation))
				case "late reload":
					// Waiting for the other answer must not hold the instance lock.
					testutil.NoError(t, a.locked(ctx, a.invalidateControllerReadsLocked))
				}
				close(release)
				if tc.scenario == "late cancel" {
					synctest.Wait()
					cancel()
				}
				<-done
				elapsed := time.Since(start)
				<-lookupDone // Allow the deliberately slow resolver to finish in the test clock.
				if elapsed > 3*time.Second || queries != tc.requests || system.Status != tc.system || core.Status != tc.core {
					t.Fatalf("elapsed=%v A requests=%d system=%+v core=%+v", elapsed, queries, system, core)
				}
				var wantSystem, wantCore string
				if tc.system == "ok" {
					wantSystem = "192.0.2.1"
				}
				if tc.core == "ok" {
					wantCore = "192.0.2.99"
				}
				if system.Answer != wantSystem || core.Answer != wantCore {
					t.Fatal("unexpected resolver answers", system, core)
				}
				if core.Status == "timeout" && core.Elapsed <= 0 || core.Status != "timeout" && core.Elapsed != 0 {
					t.Fatal("Mihomo duration included verification or system wait", core)
				}
			})
		})
	}
}

func TestDNSProbeRequiresLiveSource(t *testing.T) {
	for _, scenario := range []string{"confirmed", "TUN off", "DNS off", "unrouted", "disabled resolver", "stale generation", "restarted", "reloaded", "failed query"} {
		t.Run(scenario, func(t *testing.T) {
			a, svc := runningApp(t)
			m, generation, err := a.load()
			testutil.NoError(t, err)
			status := service.Status{Active: true, PID: 42, StartTimestampMonotonic: 3}
			a.Service = monitorService{Services: svc, inspect: func(context.Context) (service.Status, error) { return status, nil }}
			network := testNetwork{&tunService{fakeService: svc, policy: scenario != "unrouted"}}
			a.tunNetwork = func(string, string, bool) (tunControl, error) { return network, nil }
			s := Snapshot{Source: processIdentity(m.ID, status).config(generation), Generation: generation, Service: status, TUN: true, TUNActual: new(true)}
			queried := false
			a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet {
					t.Fatal("non-read request")
				}
				switch r.URL.RequestURI() {
				case "/configs":
					switch scenario {
					case "TUN off":
						return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":false}}`), nil
					case "DNS off":
						return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":true,"dns-mode":"disabled","dns-hijack":[]}}`), nil
					}
					return proxyTestResponse(r, `{"mode":"rule","tun":{"enable":true,"auto-route":true,"inet4-address":["198.19.33.1/30"]}}`), nil
				case "/dns/query?name=localhost&type=INVALID":
					resp := proxyTestResponse(r, "{}")
					resp.StatusCode = http.StatusBadRequest
					if scenario == "disabled resolver" {
						resp.StatusCode = http.StatusInternalServerError
					}
					return resp, nil
				case "/dns/query?name=localhost&type=A":
					queried = true
					switch scenario {
					case "restarted":
						status.StartTimestampMonotonic++
					case "reloaded":
						testutil.NoError(t, a.locked(r.Context(), a.invalidateControllerReadsLocked))
					case "failed query":
						return proxyTestResponse(r, "private"), nil
					}
					return proxyTestResponse(r, `{"Question":[{"Name":"localhost.","Qtype":1,"Qclass":1}],"Status":0,"Answer":[{"type":1,"data":"192.0.2.99"}]}`), nil
				default:
					t.Fatalf("unexpected controller operation %s", r.URL.RequestURI())
					return nil, nil
				}
			})
			if scenario == "stale generation" {
				s.Generation = "replaced"
				s.Source.Generation = s.Generation
			}
			system, core := a.ProbeDNSIPv4(t.Context(), "localhost", s.DNSProbeSource())
			if system.Answer == "192.0.2.99" {
				t.Fatal("core answer appeared as system data")
			}
			switch scenario {
			case "confirmed":
				if !queried || core.Answer != "192.0.2.99" || core.Status != "ok" {
					t.Fatal(core)
				}
			case "failed query":
				if !queried || core.Status != "failed" || core.Answer != "" {
					t.Fatal(core)
				}
			case "restarted", "reloaded":
				if !queried || core.Status != "discarded" || core.Answer != "" || core.Elapsed != 0 {
					t.Fatal(core, queried)
				}
			default:
				if queried || core.Status != "skipped" || core.Answer != "" {
					t.Fatal(core, queried)
				}
			}
			s.Service.PID++
			if s.DNSProbeSource() != (ConfigSource{}) {
				t.Fatal("stale TUN snapshot accepted")
			}
		})
	}
}
