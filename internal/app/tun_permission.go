package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

type permissionJournal struct {
	Old, New           string
	OldGuard, NewGuard string
	PlainIdentity      string
	Before, After      bool
	Active, Removing   bool
	Process            reloadProcess
	Request            tun.Change
	Phase              string
}

// TUNAuthorization checks the host before requesting a grant. Only the
// administrator prompt borrows the TUI's controlling terminal.
func (a *App) TUNAuthorization(ctx context.Context, revoke bool, review TUNReview) error {
	if !a.serviceCapabilities().TUN.Supported {
		return errors.New("network authorization requires Linux")
	}
	return a.locked(ctx, func() error {
		m, base, status, err := a.loadManaged(ctx)
		if err != nil {
			return err
		}
		if err := a.checkTUNReview(review, m, base.target, status); err != nil {
			return err
		}
		if (review.Authorized || review.NeedsRepair) != m.networkAdmin || revoke && !m.networkAdmin || !revoke && review.Authorized {
			return errors.New("network authorization changed. Review the current installation")
		}
		if !revoke && a.hasLiveListeners() {
			if err := tun.CheckDevice(); err != nil {
				return err
			}
		}
		if !revoke && status.Active {
			owner, err := tun.Current()
			if err != nil {
				return err
			}
			if a.foreignTUN(owner, m.ID) {
				return &tun.OccupiedError{Owner: owner}
			}
		}
		return a.changePermission(ctx, m, base, status, revoke, false)
	})
}

// changePermission also handles revocation during uninstall. Only a
// foreground grant needs device and ownership preflight.
func (a *App) changePermission(ctx context.Context, m manifest, base deployedConfig, status service.Status, revoke, removing bool) error {
	if serviceChanging(status) || !status.Active && !serviceStopped(status) {
		return errors.New("service state is changing")
	}
	next := m
	next.networkAdmin = !revoke
	next.TUN = !revoke
	next.tunIPv4Only = next.TUN && a.detectTUNIPv4Only(ctx, m)
	cfg, err := a.tunConfig(ctx, &next, base.raw)
	if err != nil {
		return err
	}
	bin, _, _ := a.paths()
	if m.networkAdmin && os.Geteuid() != 0 {
		// A plain copy also permits revocation after a lost xattr. Never
		// probe a damaged file-capability executable directly.
		dir, err := os.MkdirTemp(a.Home, ".permission-probe-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		copyPath := filepath.Join(dir, "mihomo")
		if err := copyBinary(ctx, bin, copyPath); err != nil {
			return err
		}
		bin = copyPath
	}
	sum, err := fileDigestContext(ctx, bin)
	if err != nil || sum != m.BinarySHA {
		return errors.Join(err, errors.New("Mihomo changed before authorization"))
	}
	version, err := a.binaryVersion(ctx, bin)
	if err != nil || version != m.Version {
		return errors.Join(err, errors.New("cannot confirm the installed Mihomo version"))
	}
	candidate, err := a.prepareGeoCandidate(ctx, bin, cfg)
	if err != nil {
		return err
	}
	defer candidate.Close()
	if candidate.filesChanged() {
		if err := a.validateTUNRepair(ctx, bin, base.raw, cfg, candidate); err != nil {
			return err
		}
	}
	return a.publishPermission(ctx, m, next, base, cfg, bin, status, removing, candidate)
}

// The privileged side owns only the protected core directory. User files,
// generation publication, service changes and readiness remain in this
// transaction, which can also be resumed without running sudo again.
func (a *App) publishPermission(ctx context.Context, old, next manifest, base deployedConfig, cfg []byte, source string, status service.Status, removing bool, candidate *geoCandidate) (result error) {
	allowOccupied := old.networkAdmin && next.networkAdmin && a.dormantUpgrade(ctx, old, status)
	req := tun.Change{Approval: a.tunApproval(next), Operation: tun.NewOperation(), Revoke: !next.networkAdmin}
	if old.networkAdmin {
		req.Previous = old.BinarySHA
	}
	j := permissionJournal{Before: old.networkAdmin, After: next.networkAdmin, Request: req, Removing: removing}
	if j.Before != j.After && os.Geteuid() != 0 {
		// Bind cleanup to this installation's original binary on grant and
		// to the verified, private probe copy on revoke. A same-byte file
		// already at the destination must never be treated as our own.
		info, err := os.Lstat(source)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return generationChanged()
		}
		j.PlainIdentity = removalIdentity(info)
		if req.Revoke {
			ordinary := service.BinaryPath(filepath.Join(a.Home, "installation"), false)
			if _, err := os.Lstat(ordinary); !errors.Is(err, os.ErrNotExist) {
				return errors.Join(err, errors.New("ordinary core path is already occupied"))
			}
		}
	}
	authorization, err := a.authorizePermission(ctx, req, source, base, status)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, authorization.Close()) }()
	// Replacing missing databases can restart the old core. Keep validation
	// private until the administrator has accepted the exact image. A repair
	// remains a separate recoverable transaction before the protected swap.
	if candidate.filesChanged() {
		if err := a.publishPreparedGeo(ctx, base.target, old, base.raw, status, candidate); err != nil {
			return err
		}
		old, base, status, err = a.loadManaged(ctx)
		if err != nil {
			return err
		}
		next.GeoSources = old.GeoSources
	}
	tx, err := a.stageApply(base.target, next, cfg, nil)
	if err != nil {
		return err
	}
	defer tx.discard()
	if err := a.checkGenerationOwner(tx.Old, ""); err != nil {
		return err
	}
	j.Old, j.New, j.OldGuard, j.NewGuard = tx.Old, tx.New, tx.OldGuard, tx.NewGuard
	j.Active, j.Process = status.Active, profileProcess(status)
	path := filepath.Join(a.Home, permissionJournalName)
	save := func(phase string) error {
		j.Phase = phase
		raw, err := json.Marshal(j)
		if err != nil {
			return err
		}
		if err := store.Replace(path, raw, tx.raw, 0600); err != nil {
			return err
		}
		tx.adoptJournal(permissionJournalName, raw)
		return nil
	}
	if err := save("requested"); err != nil {
		return err
	}
	var permission tun.Permission
	defer func() {
		if result == nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if permission != nil {
			// A failed readiness check can follow a successful activation.
			// Keep the image and ownership slot available to the stop hook.
			if j.Phase != "requested" {
				stopErr := a.checkPermissionJournal(j, tx.raw)
				if stopErr == nil {
					_, stopErr = a.stopPermissionReplacement(cleanup, j)
				}
				result = errors.Join(result, stopErr)
			}
			result = errors.Join(result, permission.Finish(false))
		}
		if err := a.recoverPermission(cleanup, tx.raw); err != nil {
			result = permissionRecoveryFailure(result, err)
			return
		}
		tx.retain = false
	}()
	if req.Revoke && os.Geteuid() != 0 {
		ordinary := service.BinaryPath(filepath.Dir(tx.current), false)
		// Both paths are on the instance filesystem. Link publishes the
		// already verified copy atomically and refuses an occupied path.
		if err := os.Link(source, ordinary); err != nil {
			return err
		}
		if err := store.SyncDir(filepath.Dir(ordinary)); err != nil {
			return err
		}
	}
	permission, err = authorization.Stage(ctx)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return err
	}
	if err := a.checkPermissionJournal(j, tx.raw); err != nil {
		return err
	}
	if err := save("staged"); err != nil {
		return err
	}
	if status.Active {
		if err := a.Service.Action(ctx, "stop"); err != nil {
			return err
		}
		stopped, err := a.Service.Inspect(ctx)
		if err != nil || !serviceStopped(stopped) {
			return errors.Join(err, errors.New("cannot confirm that the old core exited"))
		}
	}
	if old.networkAdmin {
		c, err := a.networkFor(old.ID, "", old.tunIPv4Only)
		if err != nil {
			return err
		}
		if err := c.Cleanup(ctx, ""); err != nil {
			return err
		}
	}
	if err := a.setNetworkRegistration(ctx, j, j.After); err != nil {
		return err
	}
	if err := tx.publish(); err != nil {
		return err
	}
	confirmed, _, err := a.load()
	if err != nil {
		return err
	}
	if confirmed.networkAdmin != next.networkAdmin || confirmed.BinarySHA != next.BinarySHA {
		return generationChanged()
	}
	if next.networkAdmin && os.Geteuid() != 0 {
		if err := req.Approval.Check(os.Geteuid()); err != nil {
			return err
		}
	}
	if removing {
		// Check every removal prerequisite while the exact protected file
		// and the old generation are still available for rollback. A later
		// unlink still requires the full, fresh stopped service receipt.
		stopped, err := a.verifiedStatus(ctx)
		if err != nil || !serviceStopped(stopped) {
			return errors.Join(err, removalStateUnknown())
		}
		registration, err := a.Service.Registration()
		if err != nil || registration.Identity == "" {
			return errors.Join(err, removalChanged())
		}
		if _, err := a.inspectRemoval(ctx, confirmed, registration, true); err != nil {
			return err
		}
	} else if status.Active {
		if err := a.Service.Action(ctx, "start"); err != nil {
			return err
		}
		if err := a.confirmPermission(ctx, confirmed, tx.New, allowOccupied); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.checkPermissionJournal(j, tx.raw); err != nil {
		return err
	}
	if err := a.checkGenerationOwner(tx.New, permissionJournalName); err != nil {
		return err
	}
	if err := save("verified"); err != nil {
		return err
	}
	err = permission.Finish(true)
	permission = nil
	if err != nil {
		return err
	}
	if err := a.finishPermission(j, tx.raw, true); err != nil {
		return err
	}
	a.retainGenerations(tx.Old, tx.files)
	return nil
}

// Only an already dormant policy may stay dormant on an upgrade. Both
// observations require a different live owner, not a failed activation.
func (a *App) dormantUpgrade(ctx context.Context, m manifest, status service.Status) bool {
	if !m.TUN || !status.Active {
		return false
	}
	owner, err := tun.Current()
	if err != nil || !a.foreignTUN(owner, m.ID) || owner.Phase != tun.Active {
		return false
	}
	cfg, err := a.controllerClient(m, status.PID).Configuration(ctx)
	return err == nil && !cfg.TUN
}

func (a *App) foreignTUN(o tun.Owner, id string) bool {
	return o.PID != 0 && (o.UID != os.Geteuid() || o.Instance != id || o.Service != a.Name)
}

func permissionRecoveryFailure(operation, recovery error) error {
	return errors.Join(operation, diag.New("diagnostic.tun.permissionRecovery", "network authorization recovery remains pending: %w", recovery))
}

func checkPermissionVersion(reported, installed string, cause error) error {
	if cause != nil || !mihomo.MatchesInstalledVersion(reported, installed) {
		return errors.Join(cause, diag.New("diagnostic.tun.permissionVersion", "cannot confirm the running Mihomo version after a network permission change"))
	}
	return nil
}

func (a *App) confirmPermission(ctx context.Context, m manifest, generation string, allowOccupied bool) error {
	if err := a.waitReady(ctx, m); err != nil {
		return err
	}
	status, err := a.verifiedStatus(ctx)
	if err != nil {
		return err
	}
	uid, err := a.coreUID()
	if err != nil {
		return err
	}
	if err := tun.VerifyProcess(status.PID, uid, m.networkAdmin); err != nil {
		return err
	}
	client := a.controllerClient(m, status.PID)
	version, err := client.Version(ctx)
	if err := checkPermissionVersion(version, m.Version, err); err != nil {
		return err
	}
	cfg, err := client.Configuration(ctx)
	if err != nil {
		return err
	}
	if cfg.TUN != m.TUN {
		if m.TUN {
			if owner, e := tun.Current(); e != nil {
				return e
			} else if a.foreignTUN(owner, m.ID) {
				if allowOccupied && owner.Phase == tun.Active {
					return nil
				}
				return &tun.OccupiedError{Owner: owner}
			}
			if cause := a.activationFailure(status.PID, generation, m); cause != nil {
				return cause
			}
		}
		return diag.New("diagnostic.tun.listener", "Mihomo did not change its TUN listener. Check device conflicts, permissions and the core log.")
	}
	if m.TUN {
		c, err := a.networkFor(m.ID, "", m.tunIPv4Only)
		if err != nil {
			return err
		}
		active, err := c.Active(ctx, status.PID, cfg.TUNConfig)
		if err != nil || !active {
			return errors.Join(err, errors.New("cannot confirm the native TUN listener"))
		}
	}
	return nil
}

// No publication, including an independent GEO repair, may cross a declined
// prompt or a change of the installation, source image or running process.
func (a *App) authorizePermission(ctx context.Context, req tun.Change, source string, base deployedConfig, status service.Status) (_ tun.Authorization, err error) {
	guard, err := a.generationGuard(base.target)
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(source)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.Join(err, generationChanged())
	}
	var authorization tun.Authorization
	authorize := func() error {
		var err error
		authorization, err = req.Authorize(ctx, source)
		return err
	}
	if ask, ok := ctx.Value(permissionPromptKey{}).(func(func() error) error); ok {
		err = ask(authorize)
	} else {
		err = authorize()
	}
	if authorization != nil {
		defer func() {
			if err != nil {
				err = errors.Join(err, authorization.Close())
			}
		}()
	}
	if err != nil {
		return nil, err
	}
	if authorization == nil {
		return nil, errors.New("missing network authorization")
	}
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return nil, err
	}
	if err := a.checkGenerationOwner(base.target, ""); err != nil {
		return nil, err
	}
	current, err := a.generationGuard(base.target)
	if err != nil || current != guard {
		return nil, errors.Join(err, generationChanged())
	}
	now, err := os.Lstat(source)
	if err != nil || !os.SameFile(info, now) || info.Size() != now.Size() || !info.ModTime().Equal(now.ModTime()) {
		return nil, errors.Join(err, generationChanged())
	}
	return authorization, nil
}

type permissionPromptKey struct{}

// WithPermissionPrompt allows a frontend to suspend rendering only while
// an administrator command needs the controlling terminal.
func WithPermissionPrompt(ctx context.Context, ask func(func() error) error) context.Context {
	return context.WithValue(ctx, permissionPromptKey{}, ask)
}
