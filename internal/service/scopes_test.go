package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestSystemScopeUsesSystemManagerWithoutLinger(t *testing.T) {
	s, calls := testManager(t)
	s.Scope = System
	s.run = func(_ context.Context, command string, args ...string) ([]byte, error) {
		*calls = append(*calls, command+" "+strings.Join(args, " "))
		if command != "systemctl" || (len(args) > 0 && args[0] == "--user") {
			t.Fatalf("wrong system scope: %s %v", command, args)
		}
		if strings.Contains(strings.Join(args, " "), "--property=SystemState") {
			return []byte("SystemState=running\n"), nil
		}
		return []byte("LoadState=loaded\nActiveState=inactive\nMainPID=0\n"), nil
	}
	testutil.NoError(t, s.CheckPersistent(t.Context()))
	status, err := s.Inspect(t.Context())
	if err != nil || status.Scope != System || status.LingerKnown {
		t.Fatalf("system status: %+v %v", status, err)
	}
}

func TestBothManagersRunUnprivilegedAndKeepFixedLifecycleHooks(t *testing.T) {
	for _, scope := range []Scope{User, System} {
		s, _ := testManager(t)
		s.Scope = scope
		s.Home = "/var/lib/lazyclash/test"
		s.Lifecycle = s.Home + "/installation/lazyclash"
		base := filepath.Dir(s.Lifecycle)
		bin, config, data := filepath.Join(base, "mihomo"), filepath.Join(base, "current/config.yaml"), filepath.Join(base, "runtime")
		testutil.NoError(t, s.Install(t.Context(), bin, config, data))
		path := filepath.Join(s.UnitDir, s.Name+".service")
		raw, err := os.ReadFile(path)
		testutil.NoError(t, err)
		unit := string(raw)
		prefix := ":"
		if scope == System {
			prefix = "+:"
			if !strings.Contains(unit, "User="+s.Account()) || !strings.Contains(unit, "WantedBy=multi-user.target") || !strings.Contains(unit, "CapabilityBoundingSet=\nAmbientCapabilities=\n") {
				t.Fatal("missing dedicated system account or capability boundary")
			}
		} else if !strings.Contains(unit, `ExecStart=:"`+s.Lifecycle+`" __service exec-core --home "`+s.Home+`" --service-name `+s.Name+"\n") {
			t.Fatal("user core must clear inherited capabilities before exec")
		}
		for _, hook := range []string{"ExecStartPre", "ExecStartPost", "ExecStopPost"} {
			if !strings.Contains(unit, hook+"="+prefix) {
				t.Fatalf("bad %s hook scope for %s", hook, scope)
			}
		}
		if strings.Contains(unit, "CAP_NET_") || !strings.Contains(unit, "NoNewPrivileges=true") {
			t.Fatal("Mihomo gained network capabilities")
		}
		s.run = func(context.Context, string, ...string) ([]byte, error) {
			return []byte("FragmentPath=" + path + "\nDropInPaths=\nNeedDaemonReload=no\n"), nil
		}
		testutil.NoError(t, s.Verify(t.Context(), bin, config, data))
		testutil.NoError(t, os.WriteFile(path, append(raw, []byte("AmbientCapabilities=CAP_NET_ADMIN\n")...), 0600))
		if err := s.Verify(t.Context(), bin, config, data); err == nil {
			t.Fatal("accepted privileged unit")
		}
	}
}

func TestSystemdUserLauncherRejectsUnexpectedPaths(t *testing.T) {
	s, _ := testManager(t)
	s.Scope, s.Home, s.Lifecycle = User, "/managed", "/managed/installation/lazyclash"
	for _, network := range []bool{false, true} {
		base := filepath.Dir(s.Lifecycle)
		want := [3]string{BinaryPath(base, network), filepath.Join(base, "current/config.yaml"), filepath.Join(base, "runtime")}
		for i := range want {
			paths := want
			paths[i] = "/unrelated"
			if _, err := s.definition(t.Context(), paths[0], paths[1], paths[2], network); err == nil {
				t.Errorf("accepted unrelated path %d (network=%t)", i, network)
			}
		}
	}
}

func TestAuthorizedSystemdUnitsKeepManagerAndUseOrdinaryBootFile(t *testing.T) {
	for _, scope := range []Scope{User, System} {
		s, _ := testManager(t)
		s.Scope = scope
		s.Home = "/var/lib/lazyclash/test"
		s.Lifecycle = filepath.Join(s.Home, "installation", "lazyclash")
		base := filepath.Dir(s.Lifecycle)
		bin := BinaryPath(base, scope == User)
		raw, err := s.definition(t.Context(), bin, filepath.Join(base, "current/config.yaml"), filepath.Join(base, "runtime"), true)
		testutil.NoError(t, err)
		required := []string{"ExecStartPre=", "ExecStartPost=", "ExecStopPost="}
		if scope == System {
			required = append(required, bin, BootPath(base))
		} else {
			required = append(required, `ExecStart=:"`+s.Lifecycle+`" __service exec-core`)
		}
		for _, want := range required {
			if !strings.Contains(raw, want) {
				t.Errorf("missing %s in %s unit", want, scope)
			}
		}
		if strings.Contains(raw, "CAP_NET_RAW") || strings.Contains(raw, "CAP_SYS_ADMIN") || strings.Contains(raw, "current/config.yaml") {
			t.Fatal("excessive privileges or direct TUN boot enabled")
		}
		if scope == System {
			if !strings.Contains(raw, "CapabilityBoundingSet=CAP_NET_ADMIN\nAmbientCapabilities=CAP_NET_ADMIN\n") || !strings.Contains(raw, "NoNewPrivileges=true\n") ||
				!strings.Contains(raw, "User="+s.Account()+"\n") || !strings.Contains(raw, "WantedBy=multi-user.target") {
				t.Fatal("system core must use only the dedicated account and NET_ADMIN")
			}
		} else if strings.Contains(raw, "CAP_NET_") || !strings.Contains(raw, "NoNewPrivileges=false\n") || !strings.Contains(raw, "WantedBy=default.target") {
			t.Fatal("user scope must keep the original manager and use only file capabilities")
		}
	}
}

func TestTUNLegacySystemdWritablePaths(t *testing.T) {
	const (
		home        = "/var/lib/lazyclash/fixture 50%"
		runtimePath = home + "/installation/runtime"
		runtimeOnly = `"/var/lib/lazyclash/fixture 50%%/installation/runtime"`
		withHooks   = `"/var/lib/lazyclash/fixture 50%%" "/var/lib/lazyclash/owners/0"`
	)
	for _, tc := range []struct {
		version int64
		scope   Scope
		grant   bool
		paths   string
	}{
		{219, System, false, runtimeOnly},
		{229, System, false, runtimeOnly},
		{229, System, true, withHooks},
		{232, System, true, withHooks},
		{233, System, true, runtimeOnly},
		{239, System, true, runtimeOnly},
		{229, User, true, ""},
		{232, User, true, ""},
	} {
		s, _ := testManager(t)
		s.Scope, s.Home, s.Lifecycle = tc.scope, home, home+"/installation/lazyclash"
		s.version.Store(tc.version)
		bin := BinaryPath(home+"/installation", tc.scope == User && tc.grant)
		unit, err := s.definition(t.Context(), bin, home+"/installation/current/config.yaml", runtimePath, tc.grant)
		testutil.NoError(t, err)
		if tc.scope == User {
			if strings.Contains(unit, "ReadWrite") || strings.Contains(unit, "PermissionsStartOnly") {
				t.Errorf("system sandbox in user unit for systemd %d", tc.version)
			}
			continue
		}
		if strings.Count(unit, "ReadWriteDirectories=") != 1 || !strings.Contains(unit, "\nReadWriteDirectories="+tc.paths+"\n") ||
			!strings.Contains(unit, "\nPermissionsStartOnly=true\nReadOnlyDirectories=/\n") ||
			!strings.Contains(unit, "\nUser="+s.Account()+"\n") || !strings.Contains(unit, "\nNoNewPrivileges=true\n") {
			t.Errorf("systemd %d grant=%t did not confine the core and allow the lifecycle hooks\n%s", tc.version, tc.grant, unit)
		}
	}
	s, _ := testManager(t)
	s.Scope, s.Home, s.Lifecycle = System, home, home+"/installation/lazyclash"
	s.version.Store(228)
	if _, err := s.definition(t.Context(), "/core", "/config", runtimePath, true); err == nil {
		t.Fatal("systemd without ambient capabilities accepted a grant")
	}
	s.version.Store(229)
	for _, dir := range []string{"/", "/var/lib/lazyclash/other"} {
		s.Home = dir
		if _, err := s.definition(t.Context(), "/core", "/config", runtimePath, true); err == nil {
			t.Errorf("legacy sandbox accepted unrelated home %q", dir)
		}
	}
}
