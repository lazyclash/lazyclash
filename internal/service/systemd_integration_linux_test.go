package service

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAuthorizedSystemdProcessRequiresLocalNetworkNamespace(t *testing.T) {
	s, _ := testManager(t)
	s.Home = t.TempDir()
	base := filepath.Join(s.Home, "installation")
	testutil.NoError(t, os.Mkdir(base, 0700))
	record := []byte(`{"id":"abcdefabcdefabcdefabcdef","backend":"systemd","network_admin":true}`)
	testutil.NoError(t, os.WriteFile(filepath.Join(base, InstanceFile), record, 0600))
	inspect := func(pid int, state string) (Status, error) {
		return s.parseProcess(t.Context(), s.Name, 252, systemdProperties{
			"LoadState": "loaded", "ActiveState": state, "MainPID": strconv.Itoa(pid),
		})
	}
	if _, err := inspect(2147483647, "active"); err == nil {
		t.Fatal("trusted a running service without a verifiable network namespace")
	}
	status, err := inspect(os.Getpid(), "active")
	testutil.NoError(t, err)
	if !status.Active || status.PID != os.Getpid() {
		t.Fatalf("local service was not recognized: %+v", status)
	}
	_, err = inspect(0, "inactive")
	testutil.NoError(t, err)
}

func TestSystemdCommandFallbackRequiresMissingBus(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("requires a user manager")
	}
	dir, err := os.MkdirTemp("/tmp", "lc-bus-")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("PATH", dir)
	const script = `#!/bin/sh
[ "$*" = "--user show --property=SystemState" ] || exit 1
echo called >> "$XDG_RUNTIME_DIR/calls"
echo SystemState=running
`
	testutil.NoError(t, os.WriteFile(filepath.Join(dir, "systemctl"), []byte(script), 0700))
	s, err := NewSystemd("lazyclash-bus-test")
	testutil.NoError(t, err)
	testutil.NoError(t, s.Check(t.Context()))

	// A present but untrusted or broken bus must not be silently bypassed.
	listener, err := net.Listen("unix", filepath.Join(dir, "bus"))
	testutil.NoError(t, err)
	defer listener.Close()
	go func() {
		peer, err := listener.Accept()
		if err == nil {
			defer peer.Close()
			_, _ = peer.Write([]byte("sensitive\r\n"))
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := s.Check(ctx); err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("accepted or leaked a malformed bus reply: %v", err)
	}
	if calls, err := os.ReadFile(filepath.Join(dir, "calls")); err != nil || string(calls) != "called\n" {
		t.Fatalf("unexpected fallback calls: %q, %v", calls, err)
	}
}

// Explicitly opt in on a dedicated Linux VM. These queries use the real
// manager and logind, without installing a unit or changing linger.
func TestSystemdManagerIntegration(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_SYSTEMD") != "1" {
		t.Skip("set LAZYCLASH_TEST_SYSTEMD=1 on a dedicated systemd test machine")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	s, err := NewSystemd(fmt.Sprintf("lazyclash-property-check-%d-%d", os.Getpid(), time.Now().UnixNano()))
	testutil.NoError(t, err)
	if s.Scope == User {
		// The standard buses must suffice for status, including logind.
		// Neither PATH nor alternate bus addresses may supply these answers.
		empty := t.TempDir()
		t.Setenv("PATH", empty)
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(empty, "missing"))
		t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+filepath.Join(empty, "missing"))
	}
	testutil.NoError(t, s.CheckPersistent(ctx))
	testutil.NoError(t, s.Available(ctx))
	testutil.NoError(t, s.VerifyRemoved(ctx))
	status, err := s.Inspect(ctx)
	if err != nil || status.State != "not-found" || status.Active || status.PID != 0 || status.Scope != CurrentScope() {
		t.Fatalf("unexpected absent service status: %+v, error: %v", status, err)
	}
	if s.Scope == User && (!status.LingerKnown || !status.Linger) || s.Scope == System && status.LingerKnown {
		t.Fatalf("incorrect scope-specific linger state: %+v", status)
	}
	t.Logf("actual manager queries passed: scope=%s, state=%s, lingerKnown=%t, linger=%t", status.Scope, status.State, status.LingerKnown, status.Linger)
	if s.Scope == System {
		// Exercise the host parser without registering a service or creating
		// a dedicated account. All executable paths must exist for verify.
		s.Home = t.TempDir()
		s.Lifecycle = "/usr/bin/true"
		unit, err := s.content(ctx, "/usr/bin/true", "/etc/hosts", s.Home)
		testutil.NoError(t, err)
		path := filepath.Join(s.Home, s.Name+".service")
		testutil.NoError(t, os.WriteFile(path, []byte(unit), 0600))
		_, err = s.command(ctx, "systemd-analyze", "verify", path)
		testutil.NoError(t, err)
	}
}

// This opt-in experiment owns only a uniquely named, short-lived transient
// sleep service. It never starts or changes a user's Mihomo unit.
func TestSystemdProcessUptimeIntegration(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_SYSTEMD_UPTIME") != "1" {
		t.Skip("set LAZYCLASH_TEST_SYSTEMD_UPTIME=1 on a dedicated systemd test machine")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s, err := NewSystemd(fmt.Sprintf("lazyclash-uptime-check-%d-%d", os.Getpid(), time.Now().UnixNano()))
	testutil.NoError(t, err)
	sleep, err := exec.LookPath("sleep")
	testutil.NoError(t, err)
	name := s.Name + ".service"
	version, err := s.managerVersion(ctx)
	testutil.NoError(t, err)
	args := []string{"--unit=" + name}
	if version >= 240 {
		args = append(args, "--collect", "--property=Type=exec", "--property=RuntimeMaxSec=45s")
	}
	args = append(args, sleep, "45")
	if s.Scope != System {
		args = append([]string{"--user"}, args...)
	}
	stoppedCleanly := false
	t.Cleanup(func() {
		if stoppedCleanly {
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := s.command(cleanupCtx, "systemctl", "--user", "stop", name); err != nil {
			t.Errorf("clean up isolated transient service: %v", err)
		}
	})
	if _, err := s.command(ctx, "systemd-run", args...); err != nil {
		t.Fatal(err)
	}
	inspectRunning := func() Status {
		t.Helper()
		for {
			status, err := s.Inspect(ctx)
			testutil.NoError(t, err)
			if status.Active && status.PID > 0 && !status.StartedAt.IsZero() && status.StartTimestampMonotonic > 0 {
				return status
			}
			select {
			case <-time.After(50 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal("real systemd process did not expose its start time")
				return Status{}
			}
		}
	}
	// Both transports must agree on the same running process, including
	// the invocation ID used to release its TUN reservation. StartedAt is
	// derived from two independent clock samples, so compare monotonic time.
	commands, err := NewSystemd(s.Name)
	testutil.NoError(t, err)
	commands.run = s.command
	checkCommands := func(status Status) {
		t.Helper()
		other, err := commands.Inspect(ctx)
		testutil.NoError(t, err)
		status.StartedAt, other.StartedAt = time.Time{}, time.Time{}
		if status != other {
			t.Fatalf("manager and command disagree: manager=%+v command=%+v", status, other)
		}
	}
	initial := inspectRunning()
	checkCommands(initial)
	startUptime := time.Since(initial.StartedAt)
	select {
	case <-time.After(1200 * time.Millisecond):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	// A completely new adapter has no TUI or service-manager memory to reuse.
	reopened, err := NewSystemd(s.Name)
	testutil.NoError(t, err)
	current, err := reopened.Inspect(ctx)
	if err != nil || current.PID != initial.PID || current.StartTimestampMonotonic != initial.StartTimestampMonotonic ||
		current.StartedAt.IsZero() || time.Since(current.StartedAt)-startUptime < time.Second {
		t.Fatalf("reopening reset real uptime: initial=%+v current=%+v err=%v", initial, current, err)
	}
	beforeRestart := time.Now()
	testutil.NoError(t, s.Action(ctx, "restart"))
	restarted := inspectRunning()
	checkCommands(restarted)
	if restarted.PID == initial.PID || restarted.StartTimestampMonotonic <= initial.StartTimestampMonotonic ||
		restarted.StartedAt.Before(beforeRestart.Add(-100*time.Millisecond)) {
		t.Fatalf("real restart retained previous process timing: initial=%+v restarted=%+v", initial, restarted)
	}
	testutil.NoError(t, s.Action(ctx, "stop"))
	stoppedCleanly = true
	stopped, err := s.Inspect(ctx)
	if err != nil || stopped.Active || stopped.PID != 0 || !stopped.StartedAt.IsZero() || stopped.StartTimestampMonotonic != 0 {
		t.Fatalf("real stop retained uptime: %+v err=%v", stopped, err)
	}
	t.Logf("actual process timing passed: initial PID=%d uptime=%s, reopened uptime=%s, restarted PID=%d uptime=%s, stopped state=%s",
		initial.PID, startUptime, time.Since(current.StartedAt), restarted.PID, time.Since(restarted.StartedAt), stopped.State)
}

func TestNewIgnoresRelativeXDGConfigWithoutRegisteringService(t *testing.T) {
	if CurrentScope() != User {
		t.Skip("user-scoped systemd paths")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	custom := filepath.Join(home, "config-custom")
	for value, want := range map[string]string{"": filepath.Join(home, ".config"), "../relative": filepath.Join(home, ".config"), custom: custom} {
		t.Setenv("XDG_CONFIG_HOME", value)
		got, err := NewSystemd("lazyclash-synthetic-path-test")
		if err != nil || got.UnitDir != filepath.Join(want, "systemd", "user") {
			t.Fatalf("XDG_CONFIG_HOME=%q: systemd=%+v, %v", value, got, err)
		}
	}
}
