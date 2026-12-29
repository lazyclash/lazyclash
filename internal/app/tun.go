package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

type tunTransition struct {
	Operation string `json:"operation"`
	Old       bool   `json:"old"`
	New       bool   `json:"new"`
}

// Both the approved transition and its rollback must accept the same GEO
// data. An ordinary hot switch and first authorization use the same checks.
func (a *App) validateTUNRepair(ctx context.Context, bin string, previous, nextConfig []byte, candidate *geoCandidate) error {
	sources, err := mihomo.GeoSources(previous)
	if err != nil {
		return err
	}
	if !maps.Equal(sources, candidate.Sources) {
		return diag.New("diagnostic.geo.tunSources", "GEO data sources changed; apply the profile before changing TUN")
	}
	if err := a.validateGeoCandidateConfig(ctx, bin, previous, candidate); err != nil {
		return err
	}
	after, err := inspectGeoFiles(ctx, candidate.Data, true)
	if err != nil {
		return err
	}
	// The previous DNS policy may initialize another database. Confirm
	// that the proposed policy also accepts the resulting files.
	if !maps.Equal(after, candidate.After) {
		if err := a.validateGeoCandidateConfig(ctx, bin, nextConfig, candidate); err != nil {
			return err
		}
		stable, err := hashGeoFiles(ctx, candidate.Data)
		if err != nil {
			return err
		}
		if !maps.Equal(stable, after) {
			return diag.New("diagnostic.geo.changed", "GEO data changed during validation")
		}
		candidate.After = after
	}
	return nil
}

func (a *App) validateTUN(m manifest, enabled bool) error {
	if enabled != m.TUN {
		return fmt.Errorf("saved TUN policy differs from the managed configuration")
	}
	return nil
}

// SetTUN applies the confirmed traffic scope without changing the service registration.
func (a *App) SetTUN(ctx context.Context, enabled bool) error {
	return a.setTUN(ctx, enabled, nil)
}

// TUNReview identifies the instance and process behind the confirmation.
// It contains no secret and grants no permissions.
type TUNReview struct {
	Scope, Generation       string
	Running                 bool
	Authorized, NeedsRepair bool
	Source                  ConfigSource
}

func (s Snapshot) TUNReview() TUNReview {
	return TUNReview{Scope: s.Capabilities.TUNScope, Generation: s.Generation, Running: s.Service.Active,
		Authorized: s.Capabilities.TUNAuthorized, NeedsRepair: s.Capabilities.TUNNeedsRepair, Source: s.Source}
}

func (a *App) checkTUNReview(review TUNReview, m manifest, generation string, status service.Status) error {
	if !review.Running && !serviceStopped(status) {
		return diag.New("diagnostic.runtime.tunStarted", "the core is no longer stopped; review the TUN change again")
	}
	if review.Scope != a.serviceCapabilities().TUNScope || generation != review.Generation || status.Active != review.Running ||
		status.Active && review.Source != processIdentity(m.ID, status).config(generation) {
		return diag.New("diagnostic.runtime.tunChanged", "The installation or running core changed. Review TUN again.")
	}
	return nil
}

// SetObservedTUN rechecks the reviewed state under the same installation
// lock as publication, including after a potentially long sudo prompt.
func (a *App) SetObservedTUN(ctx context.Context, enabled bool, observed TUNReview) error {
	return a.setTUN(ctx, enabled, &observed)
}

func (a *App) setTUN(ctx context.Context, enabled bool, review *TUNReview) error {
	if enabled && !a.serviceCapabilities().TUN.Supported {
		return diag.New("diagnostic.runtime.tunUnavailable", "Managed TUN requires Linux")
	}
	return a.locked(ctx, func() error {
		m, base, status, err := a.loadManaged(ctx)
		if err != nil {
			return err
		}
		bin, _, _ := a.paths()
		if serviceChanging(status) {
			return fmt.Errorf("service is changing state; wait before changing TUN")
		}
		if review != nil {
			if err := a.checkTUNReview(*review, m, base.target, status); err != nil {
				return err
			}
			if enabled && (!review.Authorized || review.NeedsRepair) {
				return diag.New("diagnostic.runtime.tunAuthorization", "Authorize TUN for this user before enabling it.")
			}
		}
		if m.TUN == enabled {
			if enabled {
				control, err := a.networkFor(m.ID, "", m.tunIPv4Only)
				if err != nil {
					return err
				}
				if err := control.VerifyAuthorization(); err != nil {
					return err
				}
			}
			if status.Active {
				cfg, err := a.client(m, status.PID).Configuration(ctx)
				if err != nil {
					return fmt.Errorf("cannot confirm the running TUN state: %w", err)
				}
				if cfg.TUN != enabled {
					if enabled {
						return a.restoreSavedTUN(ctx, m, base, status)
					}
					return errors.New("unexpected unmanaged TUN listener. Restart the managed service")
				}
				if enabled {
					network, err := a.networkFor(m.ID, "", a.activeTUNIPv4Only(m))
					if err != nil {
						return err
					}
					active, err := network.Active(ctx, status.PID, cfg.TUNConfig)
					if err != nil {
						return err
					}
					if !active {
						return errors.New("the saved TUN has no active routing session")
					}
				}
			}
			return nil
		}
		change := &tunTransition{Old: m.TUN, New: enabled, Operation: tun.NewOperation()}
		only := m.tunIPv4Only
		if enabled {
			only = a.detectTUNIPv4Only(ctx, m)
		} else if status.Active {
			only = a.activeTUNIPv4Only(m)
		}
		c, err := a.networkFor(m.ID, change.Operation, only)
		if err != nil {
			return err
		}
		if enabled {
			if err := c.VerifyAuthorization(); err != nil {
				return err
			}
			// A refused activation must leave an ordinary running proxy alone.
			// Prepare rechecks ownership under the namespace lock after validation.
			if status.Active {
				if err := c.Check(ctx); err != nil {
					return err
				}
			}
		}
		nextManifest := m
		nextManifest.TUN = enabled
		nextManifest.tunIPv4Only = enabled && only
		nextConfig, err := a.tunConfig(ctx, &nextManifest, base.raw)
		if err != nil {
			return err
		}
		candidate, err := a.prepareGeoCandidate(ctx, bin, nextConfig)
		if err != nil {
			return err
		}
		defer candidate.Close()
		if candidate.filesChanged() {
			// Keep a separately committed repair usable for rollback.
			if err := a.validateTUNRepair(ctx, bin, base.raw, nextConfig, candidate); err != nil {
				return err
			}
			if err := a.publishPreparedGeo(ctx, base.target, m, base.raw, status, candidate); err != nil {
				return err
			}
			m, base, err = a.loadCurrent()
			if err != nil {
				return err
			}
			nextManifest.GeoSources = m.GeoSources
			status, err = a.profileServiceStatus(ctx)
			if err != nil {
				return err
			}
		}
		tx, err := a.stageApply(base.target, nextManifest, nextConfig, candidate)
		if err != nil {
			return err
		}
		defer tx.discard()
		observed, err := a.Service.Inspect(ctx)
		if err != nil {
			return err
		}
		if review != nil && !review.Running && !serviceStopped(observed) {
			return diag.New("diagnostic.runtime.tunStarted", "the core is no longer stopped; review the TUN change again")
		}
		if observed.Active != status.Active || observed.State != status.State || profileProcess(observed) != profileProcess(status) {
			return fmt.Errorf("service changed while validating TUN; retry")
		}
		tx.Active, tx.HotReload = status.Active, true
		tx.TUNChange = change
		if err := tx.begin(); err != nil {
			return err
		}
		defer c.Unlock()
		rollback := func(cause error) error {
			c.Unlock()
			cleanup, cancel := cleanupContext()
			defer cancel()
			return errors.Join(cause, tx.restore(cleanup))
		}
		if status.Active {
			cfg, err := mihomo.ReadTUNConfig(nextConfig)
			if err != nil {
				return errors.Join(err, tx.cancelBeforePublish())
			}
			if err := c.Lock(ctx, status.PID, status.Invocation, cfg); err != nil {
				return errors.Join(err, tx.cancelBeforePublish())
			}
			if err := stageTUNNetwork(ctx, c, enabled); err != nil {
				// The API has not been contacted. The old listener is intact.
				return errors.Join(err, tx.cancelBeforePublish())
			}
		} else if enabled {
			if err := c.Check(ctx); err != nil {
				return errors.Join(err, tx.cancelBeforePublish())
			}
		}
		if err := tx.publish(); err != nil {
			return rollback(err)
		}
		if status.Active {
			if err := a.applyTUNReady(ctx, c, nextManifest, status, &tx.pending, &tx.raw, base.raw, nextConfig); err != nil {
				return rollback(err)
			}
		} else if err := a.checkProfileProcess(ctx, status); err != nil {
			return rollback(err)
		}
		if err := ctx.Err(); err != nil {
			return rollback(err)
		}
		if err := tx.finish(rollback); err != nil {
			return err
		}
		a.retainGenerations(tx.Old, tx.files)
		return nil
	})
}

func (a *App) tunConfig(ctx context.Context, next *manifest, raw []byte) ([]byte, error) {
	built, err := a.buildAppliedRecipe(ctx, *next)
	if err == nil {
		next.useBuild(built)
		return built.config, nil
	}
	// Losing the original inputs must never prevent disabling host TUN.
	next.DNSOrigins = mihomo.DNSOrigins{}
	if next.TUN && next.Build != nil {
		return nil, err
	}
	return next.TUNRestore.Reapply(mihomo.BuildOptions{
		Base: raw, Controller: next.Controller, Secret: next.Secret, Listeners: next.Listeners,
		MixedPort: next.Port, ProxyUsers: next.proxyUsers, AccessRules: &next.accessRules,
		TUN: next.TUN, TUNIPv4Only: next.tunIPv4Only, TUNSettings: next.TUNSettings,
	})
}

// The first check is made on hot activation. Cold starts, including manager
// restarts and boot, run the same check again before creating the interface.
func (a *App) detectTUNIPv4Only(ctx context.Context, m manifest) bool {
	check := a.tunIPv6Available
	if check == nil {
		check = tun.IPv6Available
	}
	return m.CoreSettings.IPv6 == "off" || !check(ctx)
}

func (a *App) readTUNFamily(id string) (ipv4Only, found bool) {
	if a.tunDeviceFamily != nil {
		return a.tunDeviceFamily(a.Name)
	}
	o, err := tun.Current()
	if err != nil || o.Instance != id || o.Service != a.Name || o.UID != os.Geteuid() || o.Phase != tun.Active {
		return false, false
	}
	return tun.DeviceIPv4Only(o.Device)
}

// Never probe through a live queue. The network may have changed since
// the generation was written while the service was stopped.
func (a *App) activeTUNIPv4Only(m manifest) bool {
	if only, found := a.readTUNFamily(m.ID); found {
		return only
	}
	return m.tunIPv4Only
}

// An empty address list can be an instruction in the old profile or
// the result of automatic detection. Only the second should carry over
// to a different profile. An IPv4-only link cannot handle the IPv6 probe.
func (a *App) profileTUNIPv4Only(ctx context.Context, m manifest, next buildRecord) bool {
	if !m.TUN || m.changedFamily || m.Build == nil || reflect.DeepEqual(*m.Build, next) {
		return m.tunIPv4Only
	}
	only := a.activeTUNIPv4Only(m)
	if !only || !m.tunIPv4Only || m.CoreSettings.IPv6 == "off" {
		return only
	}
	authored, err := a.authoredTUNIPv6(ctx, m)
	if err != nil || !authored {
		return true
	}
	return a.detectTUNIPv4Only(ctx, m)
}

// The verified generation alone cannot distinguish a generated [] from
// an authored one. Inspect the pinned inputs with automatic addressing off.
func (a *App) authoredTUNIPv6(ctx context.Context, m manifest) (bool, error) {
	if m.Build == nil {
		return false, nil
	}
	m.TUN = false
	ordinary, err := a.buildRecipe(ctx, *m.Build, m)
	if err != nil {
		return false, err
	}
	fields, err := mihomo.ReadTUNConfig(ordinary)
	return fields.Inet6Address != nil, err
}

// A restart on a different network can select a different family from the
// immutable generation. Keep that choice for subsequent reloads, including
// GEO guard payloads. A user-specified address list always wins.
func (a *App) resolveTUNConfig(ctx context.Context, m manifest, payload []byte) ([]byte, error) {
	only := a.activeTUNIPv4Only(m)
	if only == m.tunIPv4Only {
		return payload, nil
	}
	if payload == nil {
		current, deployed, err := a.readCurrent(ctx)
		if err != nil {
			return nil, err
		}
		if current.ID != m.ID || !current.TUN {
			return nil, generationChanged()
		}
		payload = deployed.raw
	}
	if authored, err := a.authoredTUNIPv6(ctx, m); err != nil || authored {
		return payload, err
	}
	return mihomo.WithTUNFamily(payload, only)
}

type tunControl interface {
	VerifyAuthorization() error
	Check(context.Context) error
	Lock(context.Context, int, string, mihomo.TUNConfig) error
	Unlock()
	Prepare(context.Context) error
	Commit(context.Context, int, mihomo.TUNConfig) error
	Active(context.Context, int, mihomo.TUNConfig) (bool, error)
	Withdraw(context.Context) error
	Release(context.Context) error
	Cleanup(context.Context, string) error
}

func (a *App) networkFor(id, operation string, ipv4Only bool) (tunControl, error) {
	if a.tunNetwork != nil {
		return a.tunNetwork(id, operation, ipv4Only)
	}
	record, err := service.ReadInstance(filepath.Join(a.Home, "installation"))
	if err != nil {
		return nil, err
	}
	if record.ID != id || record.Backend != a.backendName() {
		return nil, errors.New("TUN installation changed")
	}
	uid, err := a.coreUID()
	if err != nil {
		return nil, err
	}
	c := &tun.Client{Approval: tun.Approval{Identity: tun.Identity{Service: a.Name, Instance: id}}, CoreUID: uid, Operation: operation, Granted: record.Network}
	if record.Network && os.Geteuid() != 0 {
		// A damaged generation can still be stopped via its stable
		// installation identity. It cannot authorize a new activation.
		if m, err := a.readApprovalManifest(); err == nil && m.ID == id {
			c.Approval = a.tunApproval(m)
		}
	}
	return c, nil
}

func (a *App) tunApproval(m manifest) tun.Approval {
	return tun.Approval{Identity: tun.Identity{Service: a.Name, Instance: m.ID}, Version: m.Version, Asset: m.CoreAsset, SHA256: m.BinarySHA}
}

func (a *App) readApprovalManifest() (manifest, error) {
	var m manifest
	base := filepath.Join(a.Home, "installation")
	target, err := os.Readlink(filepath.Join(base, "current"))
	if err != nil {
		return m, err
	}
	if !generationName.MatchString(target) {
		return m, errors.New("invalid generation")
	}
	raw, err := store.Read(filepath.Join(base, target, "manifest.json"))
	if err != nil {
		return m, err
	}
	err = json.Unmarshal(raw, &m)
	return m, err
}

func stageTUNNetwork(ctx context.Context, c tunControl, enabled bool) error {
	if enabled {
		return c.Prepare(ctx)
	}
	return c.Withdraw(ctx)
}
