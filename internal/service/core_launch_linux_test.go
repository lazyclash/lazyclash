//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestCoreLauncherDoesNotInheritControllerOverrides(t *testing.T) {
	t.Setenv("CLASH_OVERRIDE_EXTERNAL_CONTROLLER_UNIX", "/unexpected.sock")
	t.Setenv("LD_PRELOAD", "unexpected")
	cmd := exec.Command("/bin/true")
	testutil.NoError(t, ConfigureCoreLauncher(cmd, User))
	for _, v := range cmd.Env {
		if strings.HasPrefix(v, "CLASH_") || strings.HasPrefix(v, "LD_") {
			t.Fatalf("untrusted launch variable %q", v)
		}
	}
	if cmd.SysProcAttr.Pdeathsig != unix.SIGKILL {
		t.Fatal("launcher can outlive its supervisor during startup")
	}
}

func TestUserCoreDropsInheritedCapabilities(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_BUILTIN_SANDBOX") != "1" {
		t.Skip("run explicitly as root on a dedicated Linux VM")
	}
	if bin := os.Getenv("LAZYCLASH_TEST_USER_CORE"); bin != "" {
		if os.Getenv("LAZYCLASH_TEST_USER_MANAGER") == "systemd" {
			t.Fatal(ExecSystemdUserCore(bin, "/unused-config", filepath.Dir(bin), false))
		}
		t.Fatal(ExecSupervisedCore(User, os.Geteuid(), os.Getegid(), bin, "/unused-config", filepath.Dir(bin), false))
	}
	if os.Geteuid() != 0 {
		t.Fatal("launching the test identity requires root")
	}
	u, err := user.Lookup("nobody")
	testutil.NoError(t, err)
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	dir, err := os.MkdirTemp("", "lazyclash-user-core-")
	testutil.NoError(t, err)
	defer os.RemoveAll(dir)
	testutil.NoError(t, os.Chmod(dir, 0755))
	bin := filepath.Join(dir, "core")
	testutil.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\nwhile IFS= read -r line; do echo \"$line\"; done </proc/self/status\n"), 0755))
	// The test runner's umask may remove read and execute access for nobody.
	testutil.NoError(t, os.Chmod(bin, 0755))
	for _, manager := range []string{"builtin", "systemd"} {
		t.Run(manager, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestUserCoreDropsInheritedCapabilities$")
			cmd.Env = append(os.Environ(), "LAZYCLASH_TEST_USER_CORE="+bin, "LAZYCLASH_TEST_USER_MANAGER="+manager, fmt.Sprintf("LAZYCLASH_SUPERVISOR_PID=%d", os.Getpid()), "LAZYCLASH_RUN_ID="+strings.Repeat("a", 32))
			cmd.SysProcAttr = &syscall.SysProcAttr{
				Credential:  &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)},
				AmbientCaps: []uintptr{unix.CAP_NET_BIND_SERVICE},
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("launch failed: %v\n%s", err, out)
			}
			for _, key := range []string{"CapInh", "CapPrm", "CapEff", "CapAmb"} {
				if !strings.Contains(string(out), key+":\t0000000000000000\n") {
					t.Errorf("user core did not start with an empty %s", key)
				}
			}
		})
	}
}

func TestSystemCoreSandbox(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_BUILTIN_SANDBOX") != "1" {
		t.Skip("run explicitly as root on a dedicated Linux VM")
	}
	if os.Geteuid() != 0 {
		t.Fatal("sandbox test requires root")
	}
	testutil.NoError(t, builtinPlatformCheck())
	u, err := user.Lookup("nobody")
	testutil.NoError(t, err)
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	base, err := os.MkdirTemp("/var/lib", "lazyclash-core-sandbox-test-")
	testutil.NoError(t, err)
	defer os.RemoveAll(base)
	testutil.NoError(t, os.Chmod(base, 0755))
	sentinel, err := os.CreateTemp("/tmp", "lazyclash-sandbox-")
	testutil.NoError(t, err)
	sentinel.Close()
	defer os.Remove(sentinel.Name())
	runtimeDir := filepath.Join(base, "runtime")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{runtimeDir, outside} {
		testutil.NoError(t, os.Mkdir(dir, 0700))
		testutil.NoError(t, os.Chown(dir, uid, gid))
	}
	bin := filepath.Join(base, "core")
	script := fmt.Sprintf("#!/bin/sh\nset -eu\ntest ! -e '%s'\ntest \"$(stat -c %%a /root)\" = 0\nif (: >'%s/forbidden') 2>/dev/null; then exit 3; fi\nwhile IFS= read -r line; do echo \"$line\"; done </proc/self/status >'%s/status'\n", sentinel.Name(), outside, runtimeDir)
	testutil.NoError(t, os.WriteFile(bin, []byte(script), 0755))
	testutil.NoError(t, os.Chmod(bin, 0755))
	cmd := exec.Command(os.Args[0], "-test.run=^TestSystemCoreSandboxChild$")
	cmd.Env = append(os.Environ(), "LAZYCLASH_TEST_SANDBOX_DIR="+base, fmt.Sprintf("LAZYCLASH_SUPERVISOR_PID=%d", os.Getpid()), "LAZYCLASH_RUN_ID="+strings.Repeat("a", 32))
	runtime.LockOSThread()
	out, err := cmd.CombinedOutput()
	runtime.UnlockOSThread()
	if err != nil {
		t.Fatalf("launch failed: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(filepath.Join(runtimeDir, "status"))
	testutil.NoError(t, err)
	status := make(map[string]string)
	for line := range strings.SplitSeq(string(raw), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok {
			status[key] = strings.Join(strings.Fields(value), " ")
		}
	}
	if status["Uid"] != strings.TrimSpace(strings.Repeat(u.Uid+" ", 4)) || status["Gid"] != strings.TrimSpace(strings.Repeat(u.Gid+" ", 4)) || status["Groups"] != "" || status["NoNewPrivs"] != "1" {
		t.Fatalf("incorrect process credentials: %v", status)
	}
	mask := uint64(0)
	for _, key := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"} {
		if status[key] != fmt.Sprintf("%016x", mask) {
			t.Fatalf("%s=%s want %016x", key, status[key], mask)
		}
	}
}

func TestSystemCoreSandboxChild(t *testing.T) {
	base := os.Getenv("LAZYCLASH_TEST_SANDBOX_DIR")
	if base == "" {
		t.Skip("sandbox subprocess only")
	}
	u, err := user.Lookup("nobody")
	testutil.NoError(t, err)
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)

	t.Fatal(ExecSupervisedCore(System, uid, gid, filepath.Join(base, "core"), "/unused-config", filepath.Join(base, "runtime"), false))
}
