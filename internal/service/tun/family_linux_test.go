package tun

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTUNWatchFollowsOneActivation(t *testing.T) {
	dir := t.TempDir()
	const name = "net-123.json"
	path := filepath.Join(dir, name)
	write := func(path string) {
		t.Helper()
		testutil.NoError(t, os.WriteFile(path, []byte("{}"), 0600))
	}
	write(path)
	release, err := watchRelease(path)
	testutil.NoError(t, err)
	defer release.Close()

	// Native reloads replace the record. Releasing another network
	// namespace under the same UID must not stop this watcher either.
	temp := filepath.Join(dir, "staged")
	write(temp)
	testutil.NoError(t, os.Rename(temp, path))
	other := filepath.Join(dir, "net-456.json")
	write(other)
	testutil.NoError(t, os.Remove(other))
	check := func(want bool) {
		t.Helper()
		done, err := sessionReleased(int(release.Fd()), name)
		testutil.NoError(t, err)
		if done != want {
			t.Fatalf("watch released = %t, want %t", done, want)
		}
	}
	check(false)

	// Recreate before the watcher reads. The first session must still end.
	testutil.NoError(t, os.Remove(path))
	write(path)
	check(true)
}

// Use an isolated network with a LAN address but initially no off-link route.
// The dummy device has no peer, so the check cannot depend on an Internet host.
func TestTUNAutoIPv6Route(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_TUN_IPV6") != "1" {
		t.Skip("set LAZYCLASH_TEST_TUN_IPV6=1 as root in a dedicated Linux VM")
	}
	runtime.LockOSThread()
	testutil.NoError(t, unix.Unshare(unix.CLONE_NEWNET))
	ctx := t.Context()
	const device = "MyTun"
	ip := func(args ...string) {
		t.Helper()
		err := exec.CommandContext(ctx, "ip", args...).Run()
		testutil.NoError(t, err)
	}
	ip("link", "add", "uplink", "type", "dummy")
	ip("link", "set", "uplink", "up")
	ip("-6", "address", "add", "2001:db8:42::10/64", "dev", "uplink", "nodad")
	if IPv6Available(ctx) {
		t.Fatal("a local IPv6 address alone is not an uplink")
	}
	ip("-6", "route", "add", "default", "dev", "uplink")
	if !IPv6Available(ctx) {
		t.Fatal("missed an available IPv6 route")
	}
	ip("-6", "route", "del", "default", "dev", "uplink")
	if IPv6Available(ctx) {
		t.Fatal("reused an IPv6 route after it was removed")
	}

	ip("link", "add", device, "type", "dummy")
	ip("link", "set", device, "up")
	ip("address", "add", "198.18.0.1/30", "dev", device)
	for _, ipv4Only := range []bool{true, false} {
		if !ipv4Only {
			ip("-6", "address", "add", "fdfe:dcba:9876::1/126", "dev", device, "nodad")
		}
		if only, found := DeviceIPv4Only(device); !found || only != ipv4Only {
			t.Fatalf("observed IPv4 only=%t, found=%t", only, found)
		}
	}

	// The tunnel keeps the preferred route throughout the switch. A
	// local address on uplink is insufficient without an off-link route.
	tunnel, err := net.InterfaceByName(device)
	testutil.NoError(t, err)
	ip("-6", "route", "add", "default", "dev", device, "metric", "10")
	check := func(want bool) {
		t.Helper()
		got, err := UplinkIPv6Available(ctx, tunnel.Index)
		testutil.NoError(t, err)
		if got != want {
			t.Fatalf("usable IPv6 outside the TUN = %t, want %t", got, want)
		}
	}
	// Generate each next event on the same thread so the subscriber and
	// the ip subprocess always use this test's private network namespace.
	watch, stop := context.WithTimeout(ctx, 12*time.Second)
	defer stop()
	step := 0
	testutil.NoError(t, WatchNetwork(watch, os.Getpid(), nil, func(context.Context) error {
		step++
		switch step {
		case 1:
			check(false)
			ip("-6", "route", "add", "default", "dev", "uplink", "metric", "50")
		case 2:
			check(true)
			ip("-6", "route", "del", "default", "dev", "uplink", "metric", "50")
		case 3:
			check(false)
			stop()
		}
		return nil
	}))
	if step != 3 {
		t.Fatalf("observed %d of 3 expected uplink states", step)
	}
}
