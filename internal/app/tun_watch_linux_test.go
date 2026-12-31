package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTUNNetworkChangesAdaptOnlyLiveFamily(t *testing.T) {
	for _, initial := range []bool{false, true} {
		ctx := t.Context()
		a, svc := installedApp(t)
		s := attachTUN(t, a, svc)
		a.tunIPv6Available = func(context.Context) bool { return initial }
		testutil.NoError(t, a.SetTUN(ctx, true))
		m, base, err := a.loadCurrent()
		testutil.NoError(t, err)
		s.active, s.policy = true, true
		status, err := s.Inspect(ctx)
		testutil.NoError(t, err)
		v6 := initial
		a.tunDeviceFamily = func(string) (bool, bool) { return !v6, true }
		a.tunIPv6Available = func(context.Context) bool { t.Fatal("unbound live probe"); return false }
		previous := a.HTTP.Transport
		reloads := 0
		a.HTTP.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/configs" {
				switch r.Method {
				case http.MethodGet:
					addresses := "[]"
					if v6 {
						addresses = `["fdfe:dcba:9876::1/126"]`
					}
					body := `{"mode":"rule","tun":{"enable":true,"inet6-address":` + addresses + `}}`
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				case http.MethodPut:
					var body struct{ Payload string }
					testutil.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					cfg, err := mihomo.ReadAppliedConfig([]byte(body.Payload), "", mihomo.GeneralSettings{})
					testutil.NoError(t, err)
					if !cfg.TUN || cfg.General.IPv6 != "on" || cfg.TUNIPv4Only != v6 {
						t.Fatalf("wrong family from live IPv6=%t", v6)
					}
					v6 = !cfg.TUNIPv4Only
					reloads++
				default:
					t.Fatal("unexpected config operation", r.Method)
				}
			}
			return previous.RoundTrip(r)
		})
		for _, want := range []bool{initial, !initial, !initial, initial} {
			testutil.NoError(t, a.adaptTUNFamily(ctx, m, base, status, !want))
			if v6 != want {
				t.Fatalf("got IPv6=%t, want %t", v6, want)
			}
			_, current, err := a.loadCurrent()
			testutil.NoError(t, err)
			if base.target != current.target || !bytes.Equal(current.raw, base.raw) || len(s.actions) != 0 || !s.policy {
				t.Fatal("runtime change modified generation, switch or service state")
			}
			if pending, err := a.hasRecoveryJournal(); err != nil || pending {
				t.Fatal("unexpected pending change", err)
			}
		}
		if reloads != 2 {
			t.Fatal("expected one reload per family change", reloads)
		}
	}
}

func TestTUNWatchRespectsExplicitPolicy(t *testing.T) {
	for _, fields := range []string{"[]", "['fd90:1234::1/126']", ""} {
		ctx := t.Context()
		a, svc := installedApp(t)
		s := attachTUN(t, a, svc)
		a.tunIPv6Available = func(context.Context) bool { return true }
		if fields != "" {
			testutil.NoError(t, editProfileOverrides(t, a, "", []byte("tun: {inet6-address: "+fields+"}\n")))
		} else {
			testutil.NoError(t, a.SetCoreSetting(ctx, "ipv6", "off"))
		}
		testutil.NoError(t, a.SetTUN(ctx, true))
		m, base, err := a.loadCurrent()
		testutil.NoError(t, err)
		s.active, s.policy = true, true
		status, err := s.Inspect(ctx)
		testutil.NoError(t, err)
		a.HTTP.Transport = fixtureTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("explicit IPv6 policy contacted the controller")
			return nil, nil
		})
		testutil.NoError(t, a.adaptTUNFamily(ctx, m, base, status, !m.tunIPv4Only))
	}
}

func TestTUNWatchReloadFailureAndDormantPolicy(t *testing.T) {
	ctx := t.Context()
	a, svc := installedApp(t)
	s := attachTUN(t, a, svc)
	a.tunIPv6Available = func(context.Context) bool { return false }
	testutil.NoError(t, a.SetTUN(ctx, true))
	m, base, err := a.loadCurrent()
	testutil.NoError(t, err)
	s.active = true
	status, err := s.Inspect(ctx)
	testutil.NoError(t, err)
	s.events = nil
	testutil.NoError(t, a.adaptTUNFamily(ctx, m, base, status, false))
	if len(s.events) != 0 || s.policy {
		t.Fatal("acquired a dormant policy", s.events)
	}
	s.policy, s.fail = true, "reload"
	if err := a.adaptTUNFamily(ctx, m, base, status, false); err == nil || s.fail != "" {
		t.Fatal("failed controller operation not reported", err)
	}
	if pending, err := a.hasRecoveryJournal(); err != nil || pending {
		t.Fatal("rollback did not finish", err)
	}
	_, current, err := a.loadCurrent()
	testutil.NoError(t, err)
	if base.target != current.target || !s.policy || len(s.actions) != 0 {
		t.Fatal("lost the previous active generation", s.events)
	}
}
