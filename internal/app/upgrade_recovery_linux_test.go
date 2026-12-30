package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// Stop at durable write boundaries, as if the managing process were killed.
// Recovery must not depend on any in-memory fields of generationChange.
func interruptedInstanceUpgrade(t *testing.T, step string) (*App, upgradeJournal) {
	t.Helper()
	a, _ := installedApp(t)
	previous := previousInstallation(t, a)
	u, err := a.inspectUpgrade(t.Context(), previous)
	testutil.NoError(t, err)
	tx, err := a.stageApply(u.config.target, u.old, u.config.raw, nil)
	testutil.NoError(t, err)
	j := upgradeJournal{Previous: previous, Service: a.Name, Old: tx.Old, New: tx.New, OldGuard: tx.OldGuard, NewGuard: tx.NewGuard,
		CoreSHA: u.old.BinarySHA, OldStamp: u.stamp, History: u.history, Receipt: tx.files.generationReceipt, Phase: "pending"}
	path := filepath.Join(a.Home, instanceUpgradeJournalName)
	raw := j.encode()
	testutil.NoError(t, store.Replace(path, raw, nil, 0600))
	if step == "journal" {
		return a, j
	}
	base := filepath.Join(a.Home, "installation")
	old, next := j.records()
	testutil.NoError(t, store.Replace(filepath.Join(base, service.InstanceFile), next, old, 0600))
	if step == "identity" {
		return a, j
	}
	tx.adoptJournal(instanceUpgradeJournalName, raw)
	testutil.NoError(t, tx.publish())
	if step == "current" {
		return a, j
	}
	history, err := j.historyAfter()
	testutil.NoError(t, err)
	testutil.NoError(t, store.Replace(filepath.Join(base, generationHistoryFile), history, j.History, 0600))
	if step == "committed" {
		j.Phase = step
		testutil.NoError(t, store.Replace(path, j.encode(), raw, 0600))
	}
	return a, j
}

func TestInstanceUpgradeRecoveryAtEveryPublicationBoundary(t *testing.T) {
	for _, step := range []string{"journal", "identity", "current", "history", "committed"} {
		t.Run(step, func(t *testing.T) {
			a, j := interruptedInstanceUpgrade(t, step)
			base := filepath.Join(a.Home, "installation")
			if pending, err := a.hasRecoveryJournal(); err != nil || !pending {
				t.Fatal("observers missed a pending upgrade")
			}
			testutil.NoError(t, a.recoverInstanceUpgrade(t.Context()))
			testutil.NoError(t, a.recoverInstanceUpgrade(t.Context()))
			old, next := j.records()
			target, record, history := j.Old, old, []byte(j.History)
			if step == "committed" {
				target, record = j.New, next
				var err error
				history, err = j.historyAfter()
				testutil.NoError(t, err)
			} else if _, err := os.Lstat(filepath.Join(base, j.New)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("abandoned generation was not retired")
			}
			_, got, err := a.load()
			testutil.NoError(t, err)
			if got != target || !bytes.Equal(read(t, filepath.Join(base, service.InstanceFile)), record) ||
				!bytes.Equal(read(t, filepath.Join(base, generationHistoryFile)), history) {
				t.Fatal("inconsistent generation, registration or history after recovery")
			}
			if pending, err := a.hasRecoveryJournal(); err != nil || pending {
				t.Fatal("journal not retired")
			}
			testutil.NoError(t, a.UpgradeInstance(t.Context(), nil))
			if _, legacy, err := a.previousInstance(); err != nil || legacy {
				t.Fatal("retry could not complete")
			}
		})
	}
}

func TestInstanceUpgradeLostRevocationReplyKeepsVerifiedProxy(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("only a user installation can have a per-user grant")
	}
	a, j := interruptedInstanceUpgrade(t, "history")
	path := filepath.Join(a.Home, instanceUpgradeJournalName)
	// The old helper has removed the user's receipt. The client did not
	// receive its reply and did not get to write the final commit marker.
	j.Phase, j.Revoke = "revoking", true
	testutil.NoError(t, store.Replace(path, j.encode(), read(t, path), 0600))
	testutil.NoError(t, a.UpgradeInstance(t.Context(), nil))
	testutil.NoError(t, a.UpgradeInstance(t.Context(), nil))
	m, target, err := a.load()
	testutil.NoError(t, err)
	if target != j.New || m.TUN || m.networkAdmin {
		t.Fatal("recreated an old policy or changed a verified proxy after revocation")
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("recovery retained a completed revocation journal")
	}
}

func TestInstanceUpgradeRecoveryPreservesUnrecognizedChanges(t *testing.T) {
	for _, what := range []string{"journal", "target", "identity", "old", "new", "same-content-replacement", "history", "another-operation"} {
		t.Run(what, func(t *testing.T) {
			a, j := interruptedInstanceUpgrade(t, "history")
			base := filepath.Join(a.Home, "installation")
			path := filepath.Join(a.Home, instanceUpgradeJournalName)
			switch what {
			case "journal":
				testutil.NoError(t, os.WriteFile(path, append(j.encode(), ' '), 0600))
			case "target":
				testutil.NoError(t, store.Switch(filepath.Join(base, "current"), "unmanaged", j.New))
			case "identity":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, service.InstanceFile), []byte("{}"), 0600))
			case "old":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, j.Old, "config.yaml"), []byte("foreign"), 0600))
			case "new":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, j.New, "manifest.json"), []byte("{}"), 0600))
			case "same-content-replacement":
				config := filepath.Join(base, j.Old, "config.yaml")
				raw := read(t, config)
				testutil.NoError(t, store.Replace(config, raw, raw, 0600))
			case "history":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, generationHistoryFile), []byte("external edit"), 0600))
			case "another-operation":
				testutil.NoError(t, os.WriteFile(filepath.Join(a.Home, coreJournalName), []byte("{}"), 0600))
			}
			before := read(t, path)
			target, err := os.Readlink(filepath.Join(base, "current"))
			testutil.NoError(t, err)
			if err := a.UpgradeInstance(t.Context(), nil); err == nil {
				t.Fatal("accepted an unrecognized recovery input")
			}
			got, err := os.Readlink(filepath.Join(base, "current"))
			testutil.NoError(t, err)
			if target != got || !bytes.Equal(before, read(t, path)) {
				t.Fatal("overwrote recovery evidence")
			}
			for _, g := range []string{j.Old, j.New} {
				if _, err := os.Stat(filepath.Join(base, g)); err != nil {
					t.Fatal("deleted a generation")
				}
			}
		})
	}
}

func TestInstanceUpgradeOwnsItsAccountBindingAndExcludesOtherTransactions(t *testing.T) {
	a, j := interruptedInstanceUpgrade(t, "history")
	a.userBinding = t.TempDir()
	journal := filepath.Join(a.Home, instanceUpgradeJournalName)
	// Model the first registration of an existing instance and an
	// interruption immediately before committing the new identity.
	j.Bind = true
	testutil.NoError(t, store.Replace(journal, j.encode(), read(t, journal), 0600))
	testutil.NoError(t, a.bindUserInstance())
	if err := a.recover(t.Context()); err == nil {
		t.Fatal("ordinary recovery entered an unfinished upgrade")
	}
	testutil.NoError(t, a.recoverInstanceUpgrade(t.Context()))
	if _, err := os.Stat(a.userBindingPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rollback retained a binding that did not exist before upgrade")
	}
	testutil.NoError(t, a.UpgradeInstance(t.Context(), nil))
	if got, err := a.registeredUserHome(); err != nil || got != a.Home {
		t.Fatal("upgrade did not claim the verified account binding")
	}
}
