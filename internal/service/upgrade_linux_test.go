package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestUpgradeLauncherOnlyReplacesPreviousDefinition(t *testing.T) {
	s, _ := testManager(t)
	s.Scope = User
	s.Home = t.TempDir()
	base := filepath.Join(s.Home, "installation")
	s.Lifecycle = filepath.Join(base, "lazyclash")
	path := filepath.Join(s.UnitDir, s.Name+".service")
	previous, err := s.renderDefinition(t.Context(), filepath.Join(base, "mihomo"), filepath.Join(base, "current", "config.yaml"), filepath.Join(base, "runtime"), false, true)
	testutil.NoError(t, err)
	if strings.Contains(previous, "exec-core") {
		t.Fatal("legacy unit must launch the core directly")
	}
	testutil.NoError(t, os.WriteFile(path, []byte(previous), 0600))
	reloads := 0
	override := ""
	reloadNeeded := "no"
	s.run = func(_ context.Context, command string, args ...string) ([]byte, error) {
		if command != "systemctl" {
			t.Fatalf("unexpected command %s", command)
		}
		switch args[1] {
		case "daemon-reload":
			reloads++
			reloadNeeded = "no"
			return nil, nil
		case "show":
			return []byte("LoadState=loaded\nActiveState=active\nMainPID=123\nUnitFileState=enabled\nFragmentPath=" + path + "\nDropInPaths=" + override + "\nNeedDaemonReload=" + reloadNeeded + "\n"), nil
		default:
			t.Fatalf("unexpected service action %v", args)
			return nil, nil
		}
	}
	status, err := s.InspectPrevious(t.Context())
	testutil.NoError(t, err)
	if !status.Enabled || !status.Active || status.PID != 123 {
		t.Fatal("lost state during inspection")
	}
	override = "/etc/changed.conf"
	if _, err := s.InspectPrevious(t.Context()); err == nil {
		t.Fatal("accepted external drop-in")
	}
	if err := s.SwitchLauncher(t.Context(), false); err == nil || reloads != 0 {
		t.Fatal("tried replacing an overridden unit")
	}
	testutil.NoError(t, verifyFile(path, previous))
	override = ""
	testutil.NoError(t, s.SwitchLauncher(t.Context(), false))
	next, err := os.ReadFile(path)
	testutil.NoError(t, err)
	if !strings.Contains(string(next), "__service exec-core") || strings.Contains(string(next), "CAP_NET_ADMIN") {
		t.Fatal("upgraded launcher does not use the unprivileged core")
	}
	// A kill after the rename but before daemon-reload must be recoverable.
	// Only rollback may reconcile a stale manager, and it must still refuse
	// foreign drop-ins and arbitrary content.
	reloadNeeded = "yes"
	if err := s.SwitchLauncher(t.Context(), false); err == nil || reloads != 1 {
		t.Fatal("accepted a pending reload outside rollback")
	}
	override = "/etc/changed.conf"
	if err := s.SwitchLauncher(t.Context(), true); err == nil || reloads != 1 {
		t.Fatal("reloaded an untrusted override during rollback")
	}
	testutil.NoError(t, verifyFile(path, string(next)))
	override = ""
	testutil.NoError(t, s.SwitchLauncher(t.Context(), true))
	testutil.NoError(t, verifyFile(path, previous))
	if reloadNeeded != "no" || reloads != 2 {
		t.Fatal("did not reconcile the restored launcher")
	}
	reloadNeeded = "yes"
	testutil.NoError(t, os.WriteFile(path, []byte(previous+"# local change\n"), 0600))
	for _, rollback := range []bool{false, true} {
		if err := s.SwitchLauncher(t.Context(), rollback); err == nil || reloads != 2 {
			t.Fatal("replaced locally edited service")
		}
	}
	testutil.NoError(t, verifyFile(path, previous+"# local change\n"))
}
