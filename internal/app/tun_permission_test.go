package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestTUNFormerUserGrantDoesNotAuthorizeHost(t *testing.T) {
	for name, enabled := range map[string]bool{"saved-off": false, "saved-on": true} {
		t.Run(name, func(t *testing.T) {
			a, svc := installedApp(t)
			s := attachTUN(t, a, svc)
			s.scope = service.User
			if enabled {
				testutil.NoError(t, a.SetTUN(t.Context(), true))
			}
			// Use the real grant check with a record from the single-UID layout.
			a.tunNetwork = nil
			m, before, err := a.loadCurrent()
			testutil.NoError(t, err)
			bin, _, _ := a.paths()
			path := filepath.Join(a.Home, "installation", service.InstanceFile)
			raw, err := json.Marshal(map[string]string{"id": m.ID, "backend": m.Backend, "tun_key": strings.Repeat("a", 48)})
			testutil.NoError(t, err)
			write(t, path, raw)

			if enabled && os.Geteuid() != 0 {
				if err := a.ServiceLifecycle(t.Context(), "prepare"); err == nil || !strings.Contains(err.Error(), "requires new authorization") {
					t.Fatalf("unexpected launch decision for an old TUN policy: %v", err)
				}
			}
			s.active = true
			var issue *diag.Error
			if err := a.SetTUN(t.Context(), true); !errors.As(err, &issue) || issue.Code != "diagnostic.runtime.tunAuthorization" {
				t.Fatalf("expected explicit host authorization, got %v", err)
			}
			current, after, err := a.loadCurrent()
			testutil.NoError(t, err)
			now, _, _ := a.paths()
			if current.networkAdmin || now != bin || !bytes.Equal(read(t, path), raw) {
				t.Fatal("an old user TUN record was promoted to a host grant")
			}
			if current.TUN != enabled || after.target != before.target || !bytes.Equal(after.raw, before.raw) {
				t.Fatal("rejected activation changed the saved policy or configuration")
			}
			if !s.active || len(s.actions) != 0 || s.installs != 1 || s.removes != 0 {
				t.Fatal("rejected activation disturbed the running proxy")
			}
			assertMissing(t, filepath.Join(a.Home, permissionJournalName))
			assertMissing(t, filepath.Join(a.Home, "apply-pending.json"))
		})
	}
}

func TestTUNPermissionJournalPreservesUnpublishedGrantAndRejectsDifferentTargets(t *testing.T) {
	a, svc := installedApp(t)
	attachTUN(t, a, svc)
	m, base, err := a.loadCurrent()
	testutil.NoError(t, err)
	next := m
	next.networkAdmin, next.TUN = true, true
	cfg, err := a.tunConfig(t.Context(), &next, base.raw)
	testutil.NoError(t, err)
	tx, err := a.stageApply(base.target, next, cfg, nil)
	testutil.NoError(t, err)
	defer tx.discard()
	bin, _, _ := a.paths()
	info, err := os.Lstat(bin)
	testutil.NoError(t, err)
	j := permissionJournal{
		Old: tx.Old, New: tx.New, OldGuard: tx.OldGuard, NewGuard: tx.NewGuard, PlainIdentity: removalIdentity(info),
		After: true, Phase: "requested", Request: tun.Change{Approval: a.tunApproval(next), Operation: tun.NewOperation()},
	}
	path := filepath.Join(a.Home, permissionJournalName)
	writeJournal := func(input permissionJournal) []byte {
		t.Helper()
		buf, err := json.Marshal(input)
		testutil.NoError(t, err)
		testutil.NoError(t, os.WriteFile(path, buf, 0600))
		return buf
	}
	for name, modify := range map[string]func(*permissionJournal){
		"phase":                        func(p *permissionJournal) { p.Phase = "accepted" },
		"instance":                     func(p *permissionJournal) { p.Request.Instance = strings.Repeat("c", 24) },
		"previous":                     func(p *permissionJournal) { p.Request.Previous = p.Request.SHA256 },
		"receipt":                      func(p *permissionJournal) { p.Request.Operation = "" },
		"grant direction":              func(p *permissionJournal) { p.Request.Revoke = true },
		"grant with removal":           func(p *permissionJournal) { p.Removing = true },
		"tampered previous generation": func(p *permissionJournal) { p.OldGuard = p.NewGuard },
		"recovery invocation":          func(p *permissionJournal) { p.Request.Recover = true },
		"size":                         func(p *permissionJournal) { p.Request.Size = 10 },
		"digest":                       func(p *permissionJournal) { p.Request.SHA256 = strings.Repeat("4", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			changed := j
			modify(&changed)
			buf := writeJournal(changed)
			if err := a.recoverPermission(t.Context(), buf); err == nil {
				t.Fatal("accepted inconsistent permission journal")
			}
			if string(read(t, path)) != string(buf) || len(svc.actions) != 0 {
				t.Fatal("changed state during a rejected recovery")
			}
		})
	}
	raw := writeJournal(j)
	testutil.NoError(t, a.recoverPermission(t.Context(), raw))
	current, err := os.Lstat(bin)
	testutil.NoError(t, err)
	record, err := service.ReadInstance(filepath.Dir(bin))
	testutil.NoError(t, err)
	if !os.SameFile(info, current) || record.Network || len(svc.actions) > 0 {
		t.Fatal("interrupted authorization changed the original installation")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("completed recovery retained the pending journal")
	}
}

func TestTUNPermissionRemovalStaysBoundToReviewedAccess(t *testing.T) {
	a, svc := installedApp(t)
	m, _, err := a.load()
	testutil.NoError(t, err)
	observed := manifestSettings(m)
	observed.networkAdmin = !m.networkAdmin
	if err := a.RemoveInstalledCore(t.Context(), observed); err == nil || len(svc.actions) > 0 {
		t.Fatal("uninstall crossed a permission change")
	}
	_, _, err = a.load()
	testutil.NoError(t, err)
}

func TestTUNRemovalPreflightAllowsOnlyTheManagedBootCopy(t *testing.T) {
	a, _ := installedApp(t)
	m, _, err := a.load()
	testutil.NoError(t, err)
	base := filepath.Join(a.Home, "installation")
	write(t, service.BootPath(base), []byte("tun: {enable: false}\n"))
	if _, err = a.removalTree(m, nil); err == nil {
		t.Fatal("ordinary removal claimed an unrelated boot file")
	}
	_, err = a.inspectRemovalTree(m, nil, true)
	testutil.NoError(t, err)
	write(t, filepath.Join(base, "unrelated"), []byte("preserve"))
	if _, err = a.inspectRemovalTree(m, nil, true); err == nil {
		t.Fatal("revocation would commit before noticing an unexpected file")
	}
}

func TestTUNImageFailureRequiresAdministratorReview(t *testing.T) {
	image := filepath.Join(t.TempDir(), "mihomo")
	approved := []byte("approved image")
	m := manifest{BinarySHA: digest(approved), networkAdmin: true}
	for _, cause := range []string{"binaryUnavailable", "binaryModified", "binaryRegular"} {
		switch cause {
		case "binaryModified":
			testutil.NoError(t, os.WriteFile(image, []byte("replacement"), 0700))
		case "binaryRegular":
			testutil.NoError(t, os.Remove(image))
			testutil.NoError(t, os.Mkdir(image, 0700))
		}
		_, err := m.verifyCoreImage(t.Context(), image)
		var issue *diag.Error
		if !errors.As(err, &issue) || issue.Code != "diagnostic.tun.coreImage" {
			t.Fatalf("missing approval context for %s: %v", cause, err)
		}
		var detail *diag.Error
		if !errors.As(issue.Args[0].(error), &detail) || detail.Code != "diagnostic.installation."+cause {
			t.Fatalf("lost underlying cause for %s: %v", cause, err)
		}
	}
	testutil.NoError(t, os.Remove(image))
	testutil.NoError(t, os.WriteFile(image, approved, 0700))
	verified, err := m.verifyCoreImage(t.Context(), image)
	testutil.NoError(t, err)
	info, err := os.Stat(image)
	testutil.NoError(t, err)
	if !os.SameFile(verified, info) {
		t.Fatal("verified file does not identify the authorized image")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.verifyCoreImage(ctx, image); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation reported as an invalid image: %v", err)
	}
}

func TestPermissionRollbackStopsOnlyVerifiedReplacement(t *testing.T) {
	a, svc := installedApp(t)
	svc.active = true
	original, err := svc.Inspect(t.Context())
	testutil.NoError(t, err)
	j := permissionJournal{Active: true, Process: profileProcess(original)}
	got, err := a.stopPermissionReplacement(t.Context(), j)
	testutil.NoError(t, err)
	if !got.Active || len(svc.actions) != 0 {
		t.Fatalf("stopped original service: %v", svc.actions)
	}

	j.Process.Started++
	svc.verifyErr = errors.New("service registration changed")
	if _, err := a.stopPermissionReplacement(t.Context(), j); !errors.Is(err, svc.verifyErr) || len(svc.actions) != 0 {
		t.Fatalf("acted on unverified registration: %v, %v", svc.actions, err)
	}
	svc.verifyErr = nil
	got, err = a.stopPermissionReplacement(t.Context(), j)
	testutil.NoError(t, err)
	if !serviceStopped(got) || len(svc.actions) != 1 || svc.actions[0] != "stop" {
		t.Fatalf("replacement survived rollback: %+v, %v", got, svc.actions)
	}
	_, err = a.stopPermissionReplacement(t.Context(), j)
	testutil.NoError(t, err)
	if len(svc.actions) != 1 {
		t.Fatalf("recovery repeated the stop: %v", svc.actions)
	}
}

func TestPermissionRecoveryFailureKeepsCauses(t *testing.T) {
	api := diag.New("diagnostic.api.http", "Mihomo API returned HTTP %d", 503)
	rollback := diag.New("diagnostic.upgrade.rollbackRestart", "previous Mihomo files restored, but service recovery failed; rollback journal retained: %w", api)
	err := permissionRecoveryFailure(context.Canceled, rollback)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, rollback) || !errors.Is(err, api) ||
		!diag.RequiresAttention(err) || diag.CancellationOnly(err) {
		t.Fatal("lost the original failure, recovery diagnosis or attention classification")
	}
	zh := i18n.New(i18n.Chinese)
	if got := zh.Error(err); got != zh.Error(context.Canceled)+"\n网络授权恢复尚未完成："+zh.Error(rollback) || !strings.Contains(got, "Mihomo API 返回 HTTP 503") {
		t.Error("incomplete translation of the joined rollback failure")
	}
	if got := i18n.New(i18n.English).Error(err); got != context.Canceled.Error()+"\nnetwork authorization recovery remains pending: "+rollback.Error() {
		t.Error("English rollback diagnosis changed")
	}
}

func TestPermissionVersionDiagnostic(t *testing.T) {
	const installed = "v1.19.36"
	testutil.NoError(t, checkPermissionVersion("1.19.36", installed, nil))
	mismatch := checkPermissionVersion("untrusted version", installed, nil)
	customRulesDiagnostic(t, mismatch, "diagnostic.tun.permissionVersion")
	api := diag.New("diagnostic.api.version", "local listener did not return a Mihomo version")
	err := checkPermissionVersion("", installed, api)
	if !errors.Is(err, api) || diag.RequiresAttention(err) {
		t.Fatal("version check lost its cause or reported a pending recovery")
	}
	for lang, want := range map[string]string{
		i18n.English: "cannot confirm the running Mihomo version after a network permission change",
		i18n.Chinese: "网络授权变更后，无法确认运行中的 Mihomo 版本。",
	} {
		l := i18n.New(lang)
		if l.Error(mismatch) != want || l.Error(err) != l.Error(api)+"\n"+want {
			t.Errorf("%s version check lost its diagnosis or exposed the reported version", lang)
		}
	}
}
