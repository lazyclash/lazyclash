package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestSystemdVersionSelectsStatusProperties(t *testing.T) {
	for _, tc := range []struct {
		version              string
		invocation, restarts bool
	}{
		{"219", false, false}, {"231", false, false}, {"232", true, false},
		{"235", true, true}, {"252.39-1~deb12u1", true, true}, {"257 (257.3)", true, true},
	} {
		t.Run(tc.version, func(t *testing.T) {
			s, _ := testManager(t)
			s.version.Store(0)
			probes := 0
			s.run = func(_ context.Context, command string, args ...string) ([]byte, error) {
				if command != "systemctl" || args[0] != "--user" {
					t.Fatalf("wrong manager: %s %v", command, args)
				}
				if slices.Contains(args, "--property=Version") {
					probes++
					return []byte("Version=" + tc.version + "\n"), nil
				}
				query := strings.Join(args, " ")
				if strings.Contains(query, "NRestarts") != tc.restarts || strings.Contains(query, "InvocationID") != tc.invocation ||
					!strings.Contains(query, "ExecMainStartTimestampMonotonic") {
					t.Fatalf("unexpected properties: %s", query)
				}
				return []byte("LoadState=loaded\nActiveState=active\nMainPID=42\nUnitFileState=enabled\n"), nil
			}
			for range 2 {
				status, err := s.InspectProcess(t.Context())
				if err != nil || !status.Active || !status.Enabled || status.PID != 42 || probes != 1 {
					t.Fatalf("status=%+v err=%v probes=%d", status, err, probes)
				}
			}
		})
	}
}

func TestSystemdVersionRetriesAfterInvalidProbe(t *testing.T) {
	s, _ := testManager(t)
	s.version.Store(0)
	s.Scope = System
	output := "Version=unknown"
	s.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if !slices.Equal(args, []string{"show", "--property=Version"}) {
			t.Fatalf("unexpected query: %v", args)
		}
		return []byte(output), nil
	}
	if _, err := s.managerVersion(t.Context()); err == nil {
		t.Fatal("invalid version accepted")
	}
	output = "Version=219"
	if v, err := s.managerVersion(t.Context()); err != nil || v != 219 {
		t.Fatalf("probe did not recover: %d %v", v, err)
	}
}

func TestSystemd219UnitAndOwnership(t *testing.T) {
	for _, scope := range []Scope{System, User} {
		t.Run(string(scope), func(t *testing.T) {
			s, _ := testManager(t)
			s.version.Store(219)
			s.Scope, s.Home, s.Lifecycle = scope, "/managed", "/managed/lazyclash"
			bin, config, data := "/managed/mihomo", "/managed/config.yaml", "/managed/runtime"
			if scope == User {
				bin, config, data = "/managed/installation/mihomo", "/managed/installation/current/config.yaml", "/managed/installation/runtime"
			}
			testutil.NoError(t, s.Install(t.Context(), bin, config, data))
			path := filepath.Join(s.UnitDir, s.Name+".service")
			raw, err := os.ReadFile(path)
			testutil.NoError(t, err)
			unit := string(raw)
			required := []string{"[Service]\nType=simple\nStartLimitInterval=60s\nStartLimitBurst=5", "NoNewPrivileges=true",
				`ExecStartPre="/managed/lazyclash" __service prepare`, `ExecStartPost="/managed/lazyclash" __service ready`,
				`ExecStopPost="/managed/lazyclash" __service cleanup`}
			forbidden := []string{"Type=exec", "StartLimitIntervalSec", "ProtectSystem=strict", "ReadWritePaths=", "AmbientCapabilities=", "CAP_NET_"}
			if scope == System {
				required = append(required, `ExecStart="/managed/mihomo" -d "/managed/runtime" -f "/managed/config.yaml"`,
					"User="+s.Account(), "Group="+s.Account(), "PermissionsStartOnly=true",
					"ReadOnlyDirectories=/\n", `ReadWriteDirectories="/managed/runtime"`, "ProtectHome=true", "PrivateTmp=true", "CapabilityBoundingSet=\n")
			} else {
				required = append(required, `ExecStart="/managed/lazyclash" __service exec-core --home "/managed" --service-name `+s.Name)
				forbidden = append(forbidden, "User=", "PermissionsStartOnly=", "ReadOnlyDirectories=")
			}
			for _, want := range required {
				if !strings.Contains(unit, want) {
					t.Errorf("missing %q", want)
				}
			}
			for _, bad := range forbidden {
				if strings.Contains(unit, bad) {
					t.Errorf("unexpected %q", bad)
				}
			}
			s.run = func(context.Context, string, ...string) ([]byte, error) {
				return []byte("FragmentPath=" + path + "\nDropInPaths=\nNeedDaemonReload=no\n"), nil
			}
			testutil.NoError(t, s.Verify(t.Context(), bin, config, data))
			if _, err := s.content(t.Context(), bin, "/managed/${SECRET}", data); err == nil {
				t.Fatal("allowed environment expansion in the config path")
			}
			testutil.NoError(t, os.WriteFile(path, append(raw, []byte("User=root\n")...), 0600))
			if err := s.Verify(t.Context(), bin, config, data); err == nil {
				t.Fatal("accepted a modified unit")
			}
		})
	}
}

func TestSystemdUnitLoadDiagnosticAndRollback(t *testing.T) {
	for _, replace := range []bool{false, true} {
		s, _ := testManager(t)
		s.version.Store(219)
		file := filepath.Join(s.UnitDir, s.Name+".service")
		reloads := 0
		s.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if slices.Contains(args, "daemon-reload") {
				reloads++
				if replace && reloads == 1 {
					raw, err := os.ReadFile(file)
					testutil.NoError(t, err)
					testutil.NoError(t, os.WriteFile(file+".new", raw, 0600))
					testutil.NoError(t, os.Rename(file+".new", file))
				}
				return nil, nil
			}
			if reloads == 0 {
				return []byte("LoadState=not-found\n"), nil
			}
			return []byte("LoadState=error\nActiveState=inactive\nLoadError=secret-token\n"), nil
		}
		installErr := s.Install(t.Context(), "/mihomo", "/config", "/data")
		_, inspectErr := s.InspectProcess(t.Context())
		for _, err := range []error{installErr, inspectErr} {
			for _, lang := range []string{i18n.Chinese, i18n.English} {
				message := i18n.New(lang).Error(err)
				if !strings.Contains(message, "219") || !strings.Contains(message, s.Name+".service") ||
					!strings.Contains(message, "systemd-analyze verify") || strings.Contains(message, "secret-token") {
					t.Fatalf("unsafe or incomplete diagnostic: %s", message)
				}
			}
		}
		if _, err := os.Stat(file); reloads != 2 || replace && err != nil || !replace && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("rollback replace=%v reloads=%d stat=%v", replace, reloads, err)
		}
	}
}
