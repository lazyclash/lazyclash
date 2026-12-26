package app

import (
	"context"
	"errors"
	"net"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestProxyPortSwitchesRememberNumbersOutsideEffectiveConfig(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	settings, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	save := func(next RuntimeSettings) {
		t.Helper()
		plan, err := a.PrepareRuntimeSettingsEdit(ctx, settings, next)
		testutil.NoError(t, err)
		applyFixtureSettings(t, ctx, a, plan)
		settings, err = a.GetRuntimeSettings(ctx)
		testutil.NoError(t, err)
		if settings != next {
			t.Fatal("saved port settings did not round-trip")
		}
	}
	first, second, third := availableSettings(t), availableSettings(t), availableSettings(t)
	ports := map[ProxyPortKind]int{
		ProxyMixed: first.MixedPort, ProxyHTTP: first.ControllerPort, ProxySOCKS: second.MixedPort,
		ProxyRedir: second.ControllerPort, ProxyTProxy: third.MixedPort,
	}
	on := settings
	on.ControllerPort = 0
	for kind, port := range ports {
		on.SetProxyPort(kind, uint16(port), true)
	}
	save(on)
	off := settings
	for kind, port := range ports {
		off.SetProxyPort(kind, uint16(port), false)
	}
	save(off)
	_, deployed, err := a.loadCurrent()
	testutil.NoError(t, err)
	var cfg map[string]any
	testutil.NoError(t, yaml.Unmarshal(deployed.raw, &cfg))
	if len(settings.ListenerEndpoints()) != 0 || cfg["paused_proxy_ports"] != nil {
		t.Fatal("disabled proxy ports affected the effective listeners")
	}
	restored := settings
	for kind, port := range ports {
		number, enabled := settings.ProxyPort(kind)
		if enabled || int(number) != port || cfg[string(kind)] != 0 {
			t.Fatalf("%s should remember %d and publish zero", kind, port)
		}
		restored.SetProxyPort(kind, number, true)
	}
	if restored != on || restored.PausedPorts != (PausedProxyPorts{}) {
		t.Fatal("enabling the saved ports did not restore the original settings")
	}
	save(restored)
	if len(svc.actions) != 0 {
		t.Fatal("editing stopped listeners started the service")
	}
}

func TestPausedProxyPortDoesNotReserveSocketOrPatchLiveCore(t *testing.T) {
	a, svc := installedApp(t)
	ctx := t.Context()
	before, err := a.GetRuntimeSettings(ctx)
	testutil.NoError(t, err)
	number, enabled := before.ProxyPort(ProxyHTTP)
	after := before
	after.SetProxyPort(ProxyHTTP, number, enabled)
	if enabled || number != 7890 || after != before {
		t.Fatal("default HTTP suggestion changed the saved settings")
	}
	svc.active = true
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	testutil.NoError(t, err)
	defer busy.Close()
	port := uint16(busy.Addr().(*net.TCPAddr).Port)
	after.SetProxyPort(ProxyHTTP, port, false)
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, before, after)
	testutil.NoError(t, err)
	result, err := a.ApplyRuntimeSettings(ctx, plan)
	testutil.NoError(t, err)
	if !result.Changed || result.HotApplied || result.Restarted || result.Settings.PausedPorts.HTTP != port || len(svc.actions) != 0 {
		t.Fatal("saving a dormant number should only update the instance")
	}
	on := after
	on.SetProxyPort(ProxyHTTP, port, true)
	if _, err := a.PrepareRuntimeSettingsEdit(ctx, after, on); err == nil {
		t.Fatal("enabling a dormant port bypassed the socket check")
	}
}

func TestProxyPortPickerChecksDraftAndTransports(t *testing.T) {
	s := availableSettings(t)
	ok, err := proxyPortAvailable(s.ListenerOptions, ProxyHTTP, s.ControllerPort, s.ListenerEndpoints())
	testutil.NoError(t, err)
	if ok {
		t.Fatal("picker ignored the draft controller")
	}
	busy, err := net.ListenPacket("udp", s.ProxyListenAddress(s.MixedPort))
	testutil.NoError(t, err)
	defer busy.Close()
	for _, kind := range []ProxyPortKind{ProxyMixed, ProxyHTTP, ProxySOCKS, ProxyRedir, ProxyTProxy} {
		ok, err := proxyPortAvailable(s.ListenerOptions, kind, s.MixedPort, nil)
		testutil.NoError(t, err)
		if ok != (kind == ProxyHTTP || kind == ProxyRedir) {
			t.Fatalf("%s incorrectly handled an occupied UDP port", kind)
		}
	}
	port, err := s.RandomProxyPort(t.Context(), ProxyMixed)
	testutil.NoError(t, err)
	if port < 1024 || int(port) == s.MixedPort || int(port) == s.ControllerPort || port >= 7890 && port <= 7893 {
		t.Fatalf("unexpected suggestion %d", port)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.RandomProxyPort(ctx, ProxySOCKS); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled picker tried to allocate a port", err)
	}
}
