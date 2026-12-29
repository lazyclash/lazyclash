package app

import (
	"encoding/json"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
)

func TestSystemDNSConsentAndObservation(t *testing.T) {
	var m manifest
	if err := json.Unmarshal([]byte(`{"tun":true}`), &m); err != nil || m.SystemDNS {
		t.Fatal("existing TUN must not grant DNS consent")
	}
	active := true
	host := Snapshot{Installed: true, TUN: true, TUNActual: &active, Service: service.Status{State: "active", Active: true}, Capabilities: Capabilities{Scope: "system", TUNScope: "host", TUNAuthorized: true, TUN: Capability{Supported: true}}}
	if !host.CanChangeSystemDNS() {
		t.Fatal("verified host TUN cannot request consent")
	}
	user := host
	user.Capabilities.Scope, user.Capabilities.TUNScope = "user", "uid"
	if user.CanChangeSystemDNS() {
		t.Fatal("user TUN can request DNS")
	}
	if err := (&App{}).SetObservedSystemDNS(t.Context(), true, user.TUNReview()); err == nil {
		t.Fatal("unsupported instance accepted authorization")
	}
	off := host
	off.describeSystemDNS()
	if off.SystemDNSActual == nil || *off.SystemDNSActual {
		t.Fatal("TUN alone implies DNS")
	}
	host.SystemDNS = true
	host.describeSystemDNS()
	if host.SystemDNSActual == nil || !*host.SystemDNSActual {
		t.Fatal("verified DNS missing")
	}
	host.TUNActual, host.TUNError = nil, "resolved conflict"
	host.describeSystemDNS()
	if host.SystemDNSActual != nil || host.SystemDNSError != host.TUNError || !host.CanChangeSystemDNS() {
		t.Fatal("failed verification must allow revocation")
	}
	stopped := Snapshot{SystemDNS: true, TUN: true, Capabilities: host.Capabilities, Service: service.Status{State: "inactive"}}
	stopped.describeSystemDNS()
	if stopped.SystemDNSActual == nil || *stopped.SystemDNSActual {
		t.Fatal("stopped core reported active DNS")
	}
}

func TestSystemDNSGenerationAndRevocation(t *testing.T) {
	a, base := installedApp(t)
	network := attachTUN(t, a, base)
	ctx := t.Context()
	if err := a.SetTUN(ctx, true); err != nil {
		t.Fatal(err)
	}
	network.active = true
	snapshot, err := a.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changeSystemDNS(ctx, true, snapshot.TUNReview()); err == nil {
		t.Fatal("unverified routes accepted")
	}
	network.policy = true
	if err := a.changeSystemDNS(ctx, true, snapshot.TUNReview()); err != nil {
		t.Fatal(err)
	}
	m, current, err := a.load()
	if err != nil || !m.SystemDNS || !m.TUN || current == snapshot.Generation {
		t.Fatalf("authorization not published: %v", err)
	}
	if err := a.changeSystemDNS(ctx, false, snapshot.TUNReview()); err == nil {
		t.Fatal("stale review accepted")
	}
	network.active = false
	if err := a.SetTUN(ctx, false); err != nil {
		t.Fatal(err)
	}
	m, _, err = a.load()
	if err != nil || m.SystemDNS || m.TUN {
		t.Fatalf("TUN disable retained consent: %v", err)
	}
}
