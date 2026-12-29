package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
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
			default:
				if queried != (scenario == "restarted" || scenario == "reloaded") || core.Status != "skipped" || core.Answer != "" {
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
