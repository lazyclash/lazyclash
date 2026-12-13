package app

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
)

// Keep the manager's idea of LoadState separate from the unit on disk.
// A failed reload leaves the old definition loaded after unlink.
func removalSystemd(t *testing.T) (*App, string, string) {
	t.Helper()
	// A Systemd adapter uses the production Unix socket path length check.
	a, _ := testApp(t)
	home, err := os.MkdirTemp("/tmp", "lc-retry-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	a.Home, a.SettingsDir = home, home
	if err := installTestCore(t.Context(), a, ""); err != nil {
		t.Fatal(err)
	}
	removalRecord(t, a)
	if err := a.rememberStop(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	unit := filepath.Join(dir, a.Name+".service")
	calls := filepath.Join(dir, "calls")
	t.Setenv("PATH", dir)
	t.Setenv("TEST_UNIT", unit)
	t.Setenv("TEST_CALLS", calls)
	t.Setenv("FAIL_RELOAD", "")
	t.Setenv("TEST_PENDING", filepath.Join(home, "remove-pending.json"))
	t.Setenv("REPLACE_DURING", "")
	t.Setenv("AFTER_RELOAD", "")
	const script = `#!/bin/sh
set -eu
load=not-found
if [ -f "$TEST_UNIT.cache" ]; then read -r load < "$TEST_UNIT.cache"; fi
if [ -f "$TEST_PENDING" ] && [ -f "$TEST_UNIT.new" ]; then
  case "$*" in
    *"$REPLACE_DURING"*) /bin/mv "$TEST_UNIT.new" "$TEST_UNIT";;
  esac
fi
case "$*" in
  *ActiveState*)
    echo "LoadState=$load"
    if [ "$load" = not-found ] && [ -n "$AFTER_RELOAD" ]; then
      printf '%s\n' "$AFTER_RELOAD"
    else
      echo ActiveState=inactive; echo MainPID=0; echo UnitFileState=disabled
    fi;;
  *FragmentPath*) echo "FragmentPath=$TEST_UNIT"; echo NeedDaemonReload=no;;
  *LoadState*) echo "LoadState=$load";;
  *Linger*) echo Linger=yes;;
  *SystemState*) echo SystemState=running;;
  *daemon-reload*)
    echo reload >> "$TEST_CALLS"
    if [ "$FAIL_RELOAD" = yes ]; then exit 1; fi
    if [ -f "$TEST_UNIT" ]; then echo loaded; else echo not-found; fi > "$TEST_UNIT.cache";;
  *"disable "*) echo disable >> "$TEST_CALLS";;
  *) exit 2;;
esac
`
	for _, name := range []string{"systemctl", "loginctl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	a.Service = &service.Systemd{Name: a.Name, Scope: service.User, UnitDir: dir}
	bin, config, data := a.paths()
	if err := a.Service.Install(t.Context(), bin, config, data); err != nil {
		t.Fatal(err)
	}
	write(t, calls, nil)
	return a, unit, calls
}

func TestRemoveCoreRequiresEvidenceOfInterruptedRemoval(t *testing.T) {
	a, unit, calls := removalSystemd(t)
	if err := os.Remove(unit); err != nil {
		t.Fatal(err)
	}
	before := updateTree(t, a.Home)
	if err := a.RemoveCore(t.Context()); err == nil || len(read(t, calls)) != 0 || !maps.Equal(before, updateTree(t, a.Home)) {
		t.Fatal("a missing unit alone authorized cleanup")
	}
}

const interruptedCalls = "disable\nreload\n"

func failRemovalReload(t *testing.T, a *App, unit, calls string) {
	t.Helper()
	t.Setenv("FAIL_RELOAD", "yes")
	firstErr := a.RemoveCore(t.Context())
	if _, statErr := os.Lstat(unit); firstErr == nil || !os.IsNotExist(statErr) {
		t.Fatalf("expected partial failure after unlink, got %v", firstErr)
	}
	if got := string(read(t, calls)); got != interruptedCalls {
		t.Fatalf("first removal calls = %q", got)
	}
	if _, _, err := a.load(); err != nil {
		t.Fatalf("installation lost before successful reload: %v", err)
	}
	t.Setenv("FAIL_RELOAD", "")
}

func TestRemoveCoreRetryAfterFailedSystemdReload(t *testing.T) {
	for _, change := range []string{"unchanged", "foreign unit", "identical unit", "different unit directory", "installation tree", "runtime record"} {
		t.Run(change, func(t *testing.T) {
			a, unit, calls := removalSystemd(t)
			original := read(t, unit)
			base := filepath.Join(a.Home, "installation")
			state := filepath.Join(a.Home, "runtime-state.json")
			stop := filepath.Join(a.Home, "stop-intent.json")
			failRemovalReload(t, a, unit, calls)
			dir := filepath.Dir(unit)
			switch change {
			case "foreign unit":
				write(t, unit, []byte("[Service]\nExecStart=/unrelated\n"))
			case "identical unit":
				write(t, unit, original)
			case "different unit directory":
				dir = t.TempDir()
			case "installation tree":
				write(t, filepath.Join(base, "runtime", "cache.db"), []byte("new file"))
			case "runtime record":
				// Keep valid JSON to exercise the saved content guard.
				write(t, state, append(read(t, state), '\n'))
			}
			retry, err := New(a.Home, a.Name)
			if err != nil {
				t.Fatal(err)
			}
			retry.Service = &service.Systemd{Name: retry.Name, Scope: service.User, UnitDir: dir}
			tree, units := updateTree(t, base), updateTree(t, filepath.Dir(unit))
			runtimeBefore, stopBefore := read(t, state), read(t, stop)
			err = retry.RemoveCore(t.Context())
			if change == "unchanged" {
				if err != nil {
					t.Fatalf("retry did not finish interrupted uninstall: %v", err)
				}
				if got := string(read(t, calls)); got != interruptedCalls+"reload\n" {
					t.Fatalf("expected only the outstanding reload, calls = %q", got)
				}
				for _, path := range []string{unit, base, state, stop, filepath.Join(a.Home, "remove-pending.json")} {
					assertMissing(t, path)
				}
				return
			}
			if err == nil {
				t.Fatal("accepted a changed resource on retry")
			}
			if !maps.Equal(tree, updateTree(t, base)) || !bytes.Equal(runtimeBefore, read(t, state)) || !bytes.Equal(stopBefore, read(t, stop)) {
				t.Fatal("retry changed the installation or runtime files")
			}
			if !maps.Equal(units, updateTree(t, filepath.Dir(unit))) {
				t.Fatal("retry changed unit files or invoked disable/reload")
			}
		})
	}
}

func TestRemoveCoreRejectsUnitReplacedDuringVerification(t *testing.T) {
	for _, query := range []string{"FragmentPath", "ActiveState"} {
		t.Run(query, func(t *testing.T) {
			a, unit, calls := removalSystemd(t)
			base := filepath.Join(a.Home, "installation")
			tree := updateTree(t, base)
			// The script atomically publishes the replacement only after the
			// original identity is durable in the removal journal.
			write(t, unit+".new", read(t, unit))
			replacement, err := os.Stat(unit + ".new")
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("REPLACE_DURING", query)
			err = a.RemoveCore(t.Context())
			assertMissing(t, unit+".new")
			current, statErr := os.Stat(unit)
			if err == nil || statErr != nil || !os.SameFile(replacement, current) || len(read(t, calls)) != 0 {
				t.Fatalf("replaced unit not protected: uninstall=%v stat=%v calls=%q", err, statErr, read(t, calls))
			}
			if !maps.Equal(tree, updateTree(t, base)) {
				t.Fatal("installation changed after unit replacement")
			}
		})
	}
}

func TestRemoveCoreValidatesManagerAfterRetryingReload(t *testing.T) {
	// A missing definition alone cannot prove that the job has finished.
	for _, tc := range []struct{ name, status string }{
		{"activating", "ActiveState=activating\nMainPID=0\nUnitFileState=disabled"},
		{"deactivating", "ActiveState=deactivating\nMainPID=0\nUnitFileState=disabled"},
		{"no PID", "ActiveState=inactive\nUnitFileState=disabled"},
		{"no state", "MainPID=0\nUnitFileState=disabled"},
		{"enabled at runtime", "ActiveState=inactive\nMainPID=0\nUnitFileState=enabled-runtime"},
		{"live process", "ActiveState=inactive\nMainPID=42\nUnitFileState=disabled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, unit, calls := removalSystemd(t)
			failRemovalReload(t, a, unit, calls)
			before := updateTree(t, a.Home)
			t.Setenv("AFTER_RELOAD", tc.status)
			err := a.RemoveCore(t.Context())
			if got := string(read(t, calls)); got != interruptedCalls+"reload\n" {
				t.Fatalf("expected only a reload, calls = %q", got)
			}
			if err == nil || !maps.Equal(before, updateTree(t, a.Home)) {
				t.Fatalf("unsafe manager status did not preserve the pending installation: %v", err)
			}
		})
	}
}
