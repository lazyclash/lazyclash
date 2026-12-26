//go:build linux

package shellproxy

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTemporaryBashIgnoresUnrelatedInstallationUntilExit(t *testing.T) {
	owner := testOwner(101)
	m := stateManager(t, owner)
	testutil.NoError(t, m.ensureState())
	testutil.NoError(t, secureDir(m.installMetadata()))
	journal := m.installJournalPath("bash")
	testutil.NoError(t, atomicFile(journal, []byte("interrupted")))
	const port = 17891
	endpoint := Endpoint{Host: "127.0.0.1", Port: port}
	p := pendingRecord{Owner: owner, Temporary: true, Enabled: true, Endpoint: endpoint, Revision: 1, UpdatedAt: time.Now()}
	testutil.NoError(t, jsonFile(m.pendingPath(owner), p))
	session, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	req, err := m.readRequest(session.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, session.SessionID, req, false)
	testutil.NoError(t, m.FinalizeAttach(session.SessionID))
	loadedState(t, m, session.SessionID, port)
	status, err := m.Current()
	if err != nil || !status.Loaded || !status.Applied || status.Installed || status.State != "on" {
		t.Fatalf("temporary hook did not report its own state: %+v, %v", status, err)
	}
	testutil.NoError(t, m.Set(false, endpoint))
	clearSessionMarker(t)
	if _, err := m.Current(); !errors.Is(err, ErrInstallPending) || startupValue(t, journal) != "interrupted" {
		t.Fatalf("lost existing installation journal: %v", err)
	}
}

func TestSubshellActivationRequiresCurrentIntentAndSuccessfulAck(t *testing.T) {
	for _, change := range []bool{false, true} {
		parent := testOwner(100)
		child := parent
		child.PID = 101
		m := stateManager(t, parent)
		testutil.NoError(t, m.InstallCurrent())
		endpoint := Endpoint{Namespace: "demo", Host: "127.0.0.1", Port: 7890, Bypass: "corp.test"}
		testutil.NoError(t, m.Set(true, endpoint))
		if m.prepareSubshell(parent, child, "other", 1) == nil || m.prepareSubshell(parent, child, "demo", 2) == nil {
			t.Fatal("a foreign instance or stale revision started a subshell")
		}
		testutil.NoError(t, m.prepareSubshell(parent, child, "demo", 1))
		p, err := m.readPending(child)
		if err != nil || p.Endpoint != endpoint || p.Origin == nil || *p.Origin != parent {
			t.Fatal("lost the original request")
		}
		m.attachCaller = func(string, int) (Identity, error) { return child, nil }
		session, err := m.Attach("bash", child.PID, "")
		testutil.NoError(t, err)
		req, err := m.readRequest(session.SessionID)
		testutil.NoError(t, err)
		ackState(t, m, session.SessionID, req, true)
		if m.FinalizeAttach(session.SessionID) == nil {
			t.Fatal("failed hook acknowledged")
		}
		if _, err := m.readPending(parent); err != nil {
			t.Fatal("lost original activation on failure", err)
		}
		if change {
			testutil.NoError(t, m.Set(false, endpoint))
		}
		ackState(t, m, session.SessionID, req, false)
		testutil.NoError(t, m.FinalizeAttach(session.SessionID))
		if _, err := m.readPending(child); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("child request left pending", err)
		}
		p, err = m.readPending(parent)
		if change {
			if err != nil || p.Enabled || p.Revision != 2 {
				t.Fatal("lost later request", err)
			}
			if m.prepareSubshell(parent, child, "demo", 2) == nil {
				t.Fatal("disabled request started a shell")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal("original request left pending", err)
		}
	}
}
