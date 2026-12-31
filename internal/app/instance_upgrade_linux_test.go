package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"github.com/nelvko/lazyclash/internal/testutil"
)

// Model the original identity and its checksum without adding a legacy
// install path to production code. Real release binaries run in isolation.
func previousInstallation(t *testing.T, a *App) previousInstance {
	t.Helper()
	base := filepath.Join(a.Home, "installation")
	current, err := service.ReadInstance(base)
	testutil.NoError(t, err)
	h, raw, err := a.readGenerationHistory(base, current)
	testutil.NoError(t, err)
	prev := previousInstance{ID: current.ID, Key: randomID() + randomID(), Backend: current.Backend}
	path := filepath.Join(base, service.InstanceFile)
	b, err := json.Marshal(prev)
	testutil.NoError(t, err)
	testutil.NoError(t, store.Replace(path, b, read(t, path), 0600))
	if raw != nil {
		testutil.NoError(t, store.Replace(filepath.Join(base, generationHistoryFile), h.encodeIdentity(prev, a.Name), raw, 0600))
	}
	return prev
}

func TestInstanceUpgradePreservesCoreAndConfiguration(t *testing.T) {
	for _, state := range []string{"stopped", "running", "missing-history"} {
		t.Run(state, func(t *testing.T) {
			a, s := installedApp(t)
			applyFixtureProfile(t, a, "preserve")
			s.active = state == "running"
			s.actions = nil
			prev := previousInstallation(t, a)
			base := filepath.Join(a.Home, "installation")
			if state == "missing-history" {
				testutil.NoError(t, os.Remove(filepath.Join(base, generationHistoryFile)))
			}
			before, old, err := a.loadCurrent()
			testutil.NoError(t, err)
			calls := 0
			confirm := func(context.Context, bool) (bool, error) { calls++; return false, nil }
			a.DownloadRelease = nil
			testutil.NoError(t, a.UpgradeInstance(t.Context(), confirm))
			m, next, err := a.loadCurrent()
			testutil.NoError(t, err)
			if !os.SameFile(old.binary, next.binary) || !bytes.Equal(old.raw, next.raw) ||
				m.ID != prev.ID || m.Applied != before.Applied || m.Secret != before.Secret || m.TUN || m.networkAdmin ||
				calls != 0 || s.active != (state == "running") || len(s.actions) != 0 || old.target == next.target {
				t.Fatal("changed proxy, identity, core, policy or running state")
			}
			h, _, err := a.readGenerationHistory(base, prev.current())
			testutil.NoError(t, err)
			if _, ok := h.Entries[old.target]; ok == (state == "missing-history") || h.Current != next.target {
				t.Fatal("lost a verified receipt or issued one for preexisting files")
			}
			testutil.NoError(t, a.UpgradeInstance(t.Context(), confirm))
			_, again, err := a.load()
			testutil.NoError(t, err)
			if again != next.target || calls != 0 || len(s.actions) != 0 {
				t.Fatal("second invocation mutated the upgraded instance")
			}
		})
	}
}

func TestInstanceUpgradeKeepsDeployedYAMLWhenDisablingTUN(t *testing.T) {
	a, svc := installedApp(t)
	attachTUN(t, a, svc)
	testutil.NoError(t, a.SetTUN(t.Context(), true))
	m, deployed, err := a.loadCurrent()
	testutil.NoError(t, err)
	// Prior releases wrote instance settings absent from the subscription.
	raw := append(bytes.Clone(deployed.raw), []byte("tcp-concurrent: true\nkeep-alive-idle: 73\nprofile: {store-fake-ip: true}\n")...)
	testutil.NoError(t, a.publishProfileRefresh(t.Context(), deployed.target, m, raw))
	previousInstallation(t, a)
	approve := func(context.Context, bool) (bool, error) { return true, nil }
	testutil.NoError(t, a.UpgradeInstance(t.Context(), approve))
	cfg := appliedConfigFields(t, a)
	if cfg["tun"].(map[string]any)["enable"] != false || cfg["tcp-concurrent"] != true ||
		cfg["keep-alive-idle"] != 73 || cfg["profile"].(map[string]any)["store-fake-ip"] != true {
		t.Fatal("turning off the previous TUN lost the deployed settings")
	}
}

func TestInstanceUpgradeRequiresConsentForPreviousTUN(t *testing.T) {
	for _, decision := range []string{"no-tty", "no", "cancel", "yes", "configuration-changed", "validation-failed"} {
		t.Run(decision, func(t *testing.T) {
			a, s := installedApp(t)
			attachTUN(t, a, s)
			testutil.NoError(t, a.SetTUN(t.Context(), true))
			prev := previousInstallation(t, a)
			_, old, err := a.load()
			testutil.NoError(t, err)
			count := 0
			var confirm ConfirmInstanceUpgrade
			if decision != "no-tty" {
				confirm = func(ctx context.Context, grant bool) (bool, error) {
					count++
					if grant {
						t.Fatal("a random instance key is not a user grant")
					}
					switch decision {
					case "no":
						return false, nil
					case "cancel":
						return false, context.Canceled
					case "configuration-changed":
						s.verifyErr = errors.New("unit replaced during confirmation")
					case "validation-failed":
						a.Validate = func(context.Context, string, string, string) error { return errors.New("bad configuration") }
					}
					return true, nil
				}
			}
			err = a.UpgradeInstance(t.Context(), confirm)
			if (err == nil) != (decision == "yes") || (decision != "no-tty" && count != 1) {
				t.Fatalf("wrong consent outcome: %v", err)
			}
			if decision == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("lost cancellation")
			}
			m, target, err := a.load()
			testutil.NoError(t, err)
			record, oldFormat, err := a.previousInstance()
			testutil.NoError(t, err)
			keep := decision != "yes"
			if keep != oldFormat || keep && record != prev || keep != (target == old) || keep != m.TUN || m.networkAdmin || s.active || len(s.actions) != 0 {
				t.Fatal("incorrect TUN, service or installation state")
			}
		})
	}
}

func TestInstanceUpgradeRefusesUnverifiedInputs(t *testing.T) {
	for _, what := range []string{"core", "config", "history", "record", "link", "pending", "unit", "untracked-link"} {
		t.Run(what, func(t *testing.T) {
			a, s := installedApp(t)
			previousInstallation(t, a)
			base := filepath.Join(a.Home, "installation")
			path := filepath.Join(base, service.InstanceFile)
			switch what {
			case "core":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, "mihomo"), []byte("foreign executable"), 0700))
			case "config":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, "current", "config.yaml"), []byte("edited"), 0600))
			case "history":
				testutil.NoError(t, os.WriteFile(filepath.Join(base, generationHistoryFile), []byte("{}"), 0600))
			case "record":
				testutil.NoError(t, os.WriteFile(path, append(read(t, path), ' '), 0600))
			case "link":
				testutil.NoError(t, os.Link(path, filepath.Join(a.Home, "other")))
			case "untracked-link":
				testutil.NoError(t, os.Remove(filepath.Join(base, generationHistoryFile)))
				testutil.NoError(t, os.Link(filepath.Join(base, "current", "config.yaml"), filepath.Join(a.Home, "other")))
			case "pending":
				testutil.NoError(t, os.WriteFile(filepath.Join(a.Home, applyJournalName), []byte("{}"), 0600))
			case "unit":
				s.verifyErr = errors.New("foreign service definition")
			}
			initial := read(t, path)
			ptr, err := os.Readlink(filepath.Join(base, "current"))
			testutil.NoError(t, err)
			if err := a.UpgradeInstance(t.Context(), nil); err == nil {
				t.Fatal("accepted unsafe installation")
			}
			after, err := os.Readlink(filepath.Join(base, "current"))
			testutil.NoError(t, err)
			if !bytes.Equal(initial, read(t, path)) || after != ptr || len(s.actions) != 0 {
				t.Fatal("modified unverified installation")
			}
			if _, err := os.Lstat(filepath.Join(a.Home, instanceUpgradeJournalName)); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("published a recovery journal before verification")
			}
		})
	}
}

type upgradeBuiltin struct{ *fakeService }

func (upgradeBuiltin) BackendName() string { return service.BuiltinBackend }

func TestInstanceUpgradeRestartsOnlyRunningSupervisorAndRollsBackFailure(t *testing.T) {
	for _, fail := range []bool{true, false} {
		a, s := testApp(t)
		a.Service = upgradeBuiltin{s}
		testutil.NoError(t, installTestCore(t.Context(), a, ""))
		previousInstallation(t, a)
		s.active = true
		initial, old, err := a.load()
		testutil.NoError(t, err)
		failed := errors.New("supervisor start failed")
		s.actionHook = func(_ context.Context, action string) error {
			if fail && action == "start" && len(s.actions) == 2 {
				return failed
			}
			return nil
		}
		err = a.UpgradeInstance(t.Context(), nil)
		if fail != errors.Is(err, failed) || !fail && err != nil {
			t.Fatalf("upgrade error: %v", err)
		}
		want := []string{"stop", "start"}
		if fail {
			want = append(want, "start")
		}
		m, target, err := a.load()
		testutil.NoError(t, err)
		_, previous, err := a.previousInstance()
		testutil.NoError(t, err)
		if !s.active || !slices.Equal(s.actions, want) || previous != fail || (target == old) != fail || m.ID != initial.ID {
			t.Fatalf("wrong supervisor or rollback state: actions=%v active=%v", s.actions, s.active)
		}
		if pending, err := a.hasRecoveryJournal(); err != nil || pending {
			t.Fatal("finished transaction left a journal")
		}
	}
}
