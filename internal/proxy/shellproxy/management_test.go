package shellproxy

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestManualIntegrationLifecycleIsScopedAndPreservesIntent(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		t.Run(shell, func(t *testing.T) {
			owner := testOwner(100)
			owner.Shell = shell
			m := stateManager(t, owner)
			t.Setenv("ZDOTDIR", "")
			paths, err := m.startupPaths(shell)
			testutil.NoError(t, err)
			writeStartup(t, paths[0], "# personal settings\n")
			other := map[string]string{}
			for _, sibling := range []string{"bash", "zsh", "fish"} {
				if sibling == shell {
					continue
				}
				testutil.NoError(t, m.Install(sibling))
				rcs, err := m.startupPaths(sibling)
				testutil.NoError(t, err)
				for _, path := range append(rcs, m.IntegrationPath(sibling), m.installReceiptPath(sibling)) {
					other[path] = startupValue(t, path)
				}
				if _, err := m.ManageCurrent(sibling, RemoveIntegration); !errors.Is(err, errIntegrationChanged) {
					t.Fatalf("allowed an action on %s from %s: %v", sibling, shell, err)
				}
			}
			change := func(action IntegrationAction, want string) Status {
				t.Helper()
				before, err := m.Current()
				if err != nil || !before.CanManage(action) {
					t.Fatalf("action %s not available for %+v: %v", action, before, err)
				}
				id, err := m.ManageCurrent(shell, action)
				if err != nil || id != "" {
					t.Fatalf("%s: unexpected worker %q or error: %v", action, id, err)
				}
				after, err := m.Current()
				if err != nil || after.Integration != want {
					t.Fatalf("%s: got %+v, %v; want %s", action, after, err, want)
				}
				for path, original := range other {
					if startupValue(t, path) != original {
						t.Fatalf("%s modified another shell: %s", action, path)
					}
				}
				return after
			}

			s := change(InstallIntegration, "installed")
			if s.Desired || s.Pending || s.Loaded || s.LoadCommand != m.ActivationCommand(shell) {
				t.Fatalf("install should only offer manual loading: %+v", s)
			}
			testutil.NoError(t, m.Set(true, Endpoint{Host: "127.0.0.1", Port: 17891}))
			request := startupValue(t, m.pendingPath(owner))
			writeStartup(t, paths[0], "# updated settings\n")
			s = change(RepairIntegration, "installed")
			if !s.Desired || !s.Pending || strings.Count(startupValue(t, paths[0]), "# >>> lazyclash") != 1 {
				t.Fatal("repair lost a request or duplicated a startup reference")
			}
			testutil.NoError(t, os.Remove(m.IntegrationPath(shell)))
			change(RepairIntegration, "installed")
			receipt, _, err := m.readInstallReceipt(shell)
			testutil.NoError(t, err)
			receipt.Executable = filepath.Join(m.HomeDir, "gone")
			testutil.NoError(t, jsonFile(m.installReceiptPath(shell), receipt))
			change(UpdateIntegration, "installed")
			if startupValue(t, m.pendingPath(owner)) != request {
				t.Fatal("repair or update rewrote the activation request")
			}
			// Removal is available even if a whole block is missing.
			writeStartup(t, paths[0], "# new user config\n")
			s = change(RemoveIntegration, "uninstalled")
			if s.Desired || s.Pending || s.LoadCommand != "" || startupValue(t, paths[0]) != "# new user config\n" {
				t.Fatalf("incomplete uninstall: %+v", s)
			}
			if _, err := m.ManageCurrent(shell, RepairIntegration); !errors.Is(err, errIntegrationChanged) {
				t.Fatalf("a stale repair recreated a removed script: %v", err)
			}
		})
	}
}

func TestRemoveLoadedIntegrationChecksConflictsAndOnlyWaitsForSameShell(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	for _, name := range []string{"bash", "zsh", "fish"} {
		testutil.NoError(t, m.Install(name))
	}
	ep := Endpoint{Host: "127.0.0.1", Port: 17891}
	testutil.NoError(t, m.Set(true, ep))
	a, err := m.Attach(owner.Shell, owner.PID, "")
	testutil.NoError(t, err)
	request, err := m.readRequest(a.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, a.SessionID, request, false)
	testutil.NoError(t, m.FinalizeAttach(a.SessionID))
	loadedState(t, m, a.SessionID, ep.Port)
	rc := filepath.Join(m.HomeDir, ".bashrc")
	original := startupValue(t, rc)
	writeStartup(t, rc, original+original)
	if _, err := m.ManageCurrent(owner.Shell, RemoveIntegration); err == nil {
		t.Fatal("detached despite duplicate startup reference")
	}
	writeStartup(t, rc, "# my changes\n")
	s, err := m.Current()
	if err != nil || !s.Applied || s.State != "on" || !s.CanManage(RepairIntegration) {
		t.Fatalf("live hook hid a missing reference: %+v, %v", s, err)
	}
	_, err = m.ManageCurrent(owner.Shell, RepairIntegration)
	testutil.NoError(t, err)

	second, zsh := testOwner(101), testOwner(102)
	zsh.Shell = "zsh"
	for _, caller := range []Identity{second, zsh} {
		n := *m
		n.caller = func() (Identity, error) { return caller, nil }
		testutil.NoError(t, n.Set(true, ep))
	}
	if _, err := m.ManageCurrent("bash", RemoveIntegration); !errors.Is(err, ErrUninstallPending) {
		t.Fatalf("did not protect a first source: %v", err)
	}
	if r, err := m.readRequest(a.SessionID); err != nil || r != request {
		t.Fatal("a blocked removal changed the running shell")
	}
	testutil.NoError(t, os.Remove(m.pendingPath(second)))
	before := startupValue(t, m.pendingPath(zsh))
	id, err := m.ManageCurrent("bash", RemoveIntegration)
	if err != nil || id != a.SessionID {
		t.Fatalf("wrong worker: %q, %v", id, err)
	}
	if s, err := m.Current(); err != nil || s.Integration != "removing" || s.CanManage(InstallIntegration) || !s.Installed {
		t.Fatalf("missing pending removal: %+v %v", s, err)
	}
	detach, err := m.readRequest(id)
	testutil.NoError(t, err)
	ackState(t, m, id, detach, false)
	// The background worker must use the ticket even without a parent TTY.
	m.caller = func() (Identity, error) { return Identity{}, errUnsupportedShell }
	testutil.NoError(t, m.FinishUninstall(t.Context(), id))
	if startupValue(t, rc) != "# my changes\n" || startupValue(t, m.pendingPath(zsh)) != before {
		t.Fatal("worker changed user edits or another shell's activation")
	}
	for _, shell := range []string{"bash", "zsh", "fish"} {
		if installed, err := m.Installation(shell); err != nil || installed != (shell != "bash") {
			t.Fatalf("wrong scope for %s: %t, %v", shell, installed, err)
		}
	}
}

func TestTemporarySessionCannotManageBashStartupFiles(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.Install("bash"))
	a, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	testutil.NoError(t, jsonFile(filepath.Join(a.SessionDir, "owner.json"), ownerRecord{SessionID: a.SessionID, Owner: owner, Temporary: true}))
	t.Setenv(SessionVariable, strconv.Itoa(owner.PID)+":"+a.SessionID)
	if s, err := m.Current(); err != nil || s.Integration != "" {
		t.Fatalf("temporary shell exposed normal startup files: %+v, %v", s, err)
	}
	for _, action := range []IntegrationAction{InstallIntegration, UpdateIntegration, RepairIntegration, RemoveIntegration} {
		if _, err := m.ManageCurrent("bash", action); !errors.Is(err, errIntegrationChanged) {
			t.Fatalf("temporary shell allowed %s: %v", action, err)
		}
	}
}

func TestDeferredRemovalPreservesNewInstallation(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	a, err := m.Attach(owner.Shell, owner.PID, "")
	testutil.NoError(t, err)
	t.Setenv(SessionVariable, strconv.Itoa(owner.PID)+":"+a.SessionID)
	id, err := m.ManageCurrent("bash", RemoveIntegration)
	testutil.NoError(t, err)
	// A different terminal removes and reinstalls the exact same script
	// while the first TUI is still open and its prompt cannot run.
	n := *m
	n.caller = func() (Identity, error) { return testOwner(101), nil }
	_, err = n.ManageCurrent("bash", RemoveIntegration)
	testutil.NoError(t, err)
	_, err = n.ManageCurrent("bash", InstallIntegration)
	testutil.NoError(t, err)
	receipt := startupValue(t, m.installReceiptPath("bash"))
	detach, err := m.readRequest(id)
	testutil.NoError(t, err)
	ackState(t, m, id, detach, false)
	testutil.NoError(t, m.FinishUninstall(t.Context(), id))
	if ok, err := m.Installation("bash"); err != nil || !ok || startupValue(t, m.installReceiptPath("bash")) != receipt {
		t.Fatalf("the old worker removed the replacement: %v", err)
	}
	for _, path := range []string{m.sessionDir(id), m.uninstallTicketPath(id)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("detached session still present at %s", path)
		}
	}
}

func TestUninstallPreservesMismatchedPendingOwner(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	testutil.NoError(t, m.Set(true, Endpoint{Host: "127.0.0.1", Port: 17891}))
	pending, err := m.readPending(owner)
	testutil.NoError(t, err)
	pending.Owner.Shell = "fish"
	testutil.NoError(t, jsonFile(m.pendingPath(owner), pending))
	if _, err := m.ManageCurrent("bash", RemoveIntegration); err == nil {
		t.Fatal("accepted a mismatched pending activation")
	}
	if _, err := os.Stat(m.pendingPath(owner)); err != nil {
		t.Fatal("removed unverified activation")
	}
	if ok, err := m.Installation("bash"); !ok || err != nil {
		t.Fatal("removed the script under an unverified activation")
	}
}

func TestUninstallPreflightsJournalBeforeDetach(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	a, err := m.Attach(owner.Shell, owner.PID, "")
	testutil.NoError(t, err)
	t.Setenv(SessionVariable, strconv.Itoa(owner.PID)+":"+a.SessionID)
	request, err := m.readRequest(a.SessionID)
	testutil.NoError(t, err)
	paths, err := m.startupPaths("bash")
	testutil.NoError(t, err)
	// Each startup file fits separately. Together their before/after
	// versions would exceed the maximum journal size after base64 encoding.
	padding := strings.Repeat("#", 10<<20)
	for _, path := range paths {
		writeStartup(t, path, startupValue(t, path)+padding)
	}
	if _, err := m.ManageCurrent("bash", RemoveIntegration); !errors.Is(err, store.ErrFileSize) {
		t.Fatalf("did not reject an oversized removal: %v", err)
	}
	if got, err := m.readRequest(a.SessionID); err != nil || got != request {
		t.Fatal("detached despite an oversized transaction")
	}
	if _, err := os.Stat(m.uninstallTicketPath(a.SessionID)); !os.IsNotExist(err) {
		t.Fatal("created a ticket for a removal that cannot finish")
	}
}

func TestRepairFinishesInterruptedInstallation(t *testing.T) {
	m := stateManager(t, testOwner(100))
	testutil.NoError(t, m.prepareInstallDirs())
	exe, err := integrationExecutable()
	testutil.NoError(t, err)
	journal, err := m.planInstall("bash", exe)
	testutil.NoError(t, err)
	raw, err := json.Marshal(journal)
	testutil.NoError(t, err)
	testutil.NoError(t, atomicFile(m.installJournalPath("bash"), raw))
	if s, err := m.Current(); !errors.Is(err, ErrInstallPending) || !s.CanManage(RepairIntegration) {
		t.Fatalf("no retry available: %+v %v", s, err)
	}
	_, err = m.ManageCurrent("bash", RepairIntegration)
	testutil.NoError(t, err)
	if s, err := m.Current(); err != nil || !s.Installed || s.Desired || s.Pending {
		t.Fatalf("repair did not resume safely: %+v, %v", s, err)
	}
}
