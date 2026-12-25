package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
	"golang.org/x/sys/unix"
)

// Only replace existing DAT files in place. The updater cannot remove aliases,
// change ownership, or safely repair a broken memory-mapped database. It also
// checks the CN list in each direction, including when restoring a custom DAT.
func (a *App) canReloadGeo(ctx context.Context, m manifest, status service.Status, c *geoCandidate, change *geoTransition) bool {
	// An updater started at boot keeps running across configuration reloads.
	if status.PID <= 0 || m.CoreSettings.GeoAutoUpdate == "on" || m.GeoScheduleAtStart.pending(status, m.CoreSettings) {
		return false
	}
	if !reloadableGeoFiles(c.Before, c.After, change.Kinds) {
		return false
	}
	uid, _, err := a.geoFileOwner()
	if err != nil {
		return false
	}
	if uid < 0 {
		uid = os.Geteuid()
	}
	_, _, live := a.paths()
	for name := range c.Before {
		kind := geoFileKind(name)
		if !change.Kinds[kind] {
			continue
		}
		// An in-place write inherits permissions from a manually placed
		// file. Use the stopped-core installer if it must fix the owner or mode.
		path := filepath.Join(live, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return false
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != uid || geodata.Validate(ctx, kind, path) != nil ||
			geodata.Validate(ctx, kind, filepath.Join(c.Data, name)) != nil {
			return false
		}
	}
	return true
}

func reloadableGeoFiles(before, after map[string]string, kinds map[string]bool) bool {
	if len(before) != len(after) {
		return false
	}
	seen := make(map[string]bool)
	for name, hash := range before {
		kind := geoFileKind(name)
		if kind == "" || seen[kind] || after[name] == "" || hash != after[name] && !kinds[kind] {
			return false
		}
		seen[kind] = true
	}
	for kind := range kinds {
		if !seen[kind] || kind != "geoip" && kind != "geosite" {
			return false
		}
	}
	return true
}

func (tx *generationChange) installHotGeo(ctx context.Context, m manifest, status service.Status, deployed []byte, c *geoCandidate) error {
	a := tx.app
	// The validation directory is writable by the system service identity.
	// Freeze the exact checked bytes outside it before opening a local source.
	next, err := os.MkdirTemp(c.stage, ".reload-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(next)
	for name, hash := range selectedGeoFiles(c.After, tx.Geo.Kinds) {
		if err := copyGeoForSwitch(ctx, c.Data, next, next, name, hash, -1, -1); err != nil {
			return err
		}
	}
	if err := a.prepareGeoSwitch(ctx, tx.current, &tx.pending, &tx.raw, c); err != nil {
		return err
	}
	err = a.reloadGeo(ctx, m, status, &tx.pending, &tx.raw, deployed, next, c.Before, c.After)
	if !errors.Is(err, errGeoReloadUnsupported) || tx.Reloading != nil || ctx.Err() != nil {
		return err
	}
	// An older controller may not implement the updater. Use the original
	// stop/replace/start path only for a settled, unsupported operation.
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return err
	}
	tx.HotReload, tx.Geo.Process = false, nil
	if err := a.saveGeoJournal(&tx.pending, &tx.raw); err != nil {
		return err
	}
	if err := a.stopGeoService(ctx, true); err != nil {
		return err
	}
	if err := a.checkGeoSnapshot(ctx, c.Before); err != nil {
		return err
	}
	return a.placeGeoFiles(ctx, a.geoUndoDirectory(tx.pending), next, selectedGeoFiles(c.After, tx.Geo.Kinds), tx.Geo.Kinds)
}

var errGeoReloadUnsupported = errors.New("core does not support local GEO reload")

// Mihomo compares a download against disk before clearing its process-wide
// matchers. Never copy the new files over the live files before this POST.
func (a *App) reloadGeo(ctx context.Context, m manifest, status service.Status, p *pending, raw *[]byte, deployed []byte, next string, before, after map[string]string) error {
	paths := make(map[string]string)
	undo := a.geoUndoDirectory(*p)
	for name := range after {
		kind := geoFileKind(name)
		dir := undo
		if p.Geo.Kinds[kind] {
			dir = next
		}
		paths[kind] = filepath.Join(dir, name)
	}
	source, err := geodata.ServeLocal(ctx, paths)
	if err != nil {
		return err
	}
	defer source.Close()
	guard, err := mihomo.GeoReloadGuard(deployed, source, p.Geo.Kinds, paths["geoip"] != "")
	if err != nil {
		return err
	}
	client := a.client(m, status.PID)
	err = a.trackedReload(ctx, status, p, raw, func() (bool, error) {
		if replied, err := client.ApplyPayload(ctx, guard); err != nil {
			return replied, err
		}
		matches, err := client.GeoConfigMatches(ctx, "rule", mihomo.GeoSourceHashes(source.URLs()))
		if err != nil {
			return true, err
		}
		if !matches {
			return true, errGeoReloadUnsupported
		}
		if err := a.checkGeoSnapshot(ctx, before); err != nil {
			return true, err
		}
		if err := a.checkProfileProcess(ctx, status); err != nil {
			return true, err
		}
		return client.ReloadGeo(ctx)
	})
	if controller.GeoReloadUnsupported(err) {
		return errGeoReloadUnsupported
	}
	if err != nil {
		return err
	}
	if err := a.checkProfileProcess(ctx, status); err != nil {
		return err
	}
	for kind := range p.Geo.Kinds {
		if !source.Requested(kind) {
			return errGeoReloadUnsupported
		}
	}
	if err := a.checkGeoSnapshot(ctx, after); err != nil {
		return err
	}
	// The updater writes in place without fsync. Persist the files before the
	// new generation can become a valid startup target.
	_, _, live := a.paths()
	for name := range selectedGeoFiles(after, p.Geo.Kinds) {
		file, err := os.OpenFile(filepath.Join(live, name), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		err = file.Sync()
		if err := errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
	return store.SyncDir(live)
}

func (a *App) confirmGeoReload(ctx context.Context, m manifest, status service.Status, sources, files map[string]string) error {
	matches, err := a.client(m, status.PID).GeoConfigMatches(ctx, m.Mode, sources)
	if err != nil {
		return err
	}
	if !matches {
		return diag.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	if err := a.checkGeoSnapshot(ctx, files); err != nil {
		return err
	}
	return a.checkProfileProcess(ctx, status)
}

// A completed controller request can fail after writing only one of several
// families. Reverse that update through the same cache-clearing API while the
// startup path remains fenced. An interrupted or unconfirmed request must
// instead be drained by stopping the process before restoring any file.
func (a *App) restoreHotGeo(ctx context.Context, p *pending, raw *[]byte, published bool) error {
	m, deployed, err := a.loadGeneration(p.Old)
	if err != nil {
		return err
	}
	status, err := a.profileServiceStatus(ctx)
	if err != nil {
		return err
	}
	if !status.Active || profileProcess(status) != *p.Geo.Process {
		return diag.New("diagnostic.profile.serviceChanged", "service changed while validating the profile")
	}
	undo := a.geoUndoDirectory(*p)
	if err := a.verifyGeoUndo(ctx, *p); err != nil {
		return err
	}
	_, _, live := a.paths()
	now, err := hashGeoFiles(ctx, live)
	if err != nil {
		return err
	}
	if published {
		// All changed files were verified before publication. If one has
		// since reverted on disk, the updater would skip it as identical
		// even though the new rules may have populated its matchers.
		for name, hash := range p.Geo.Before {
			if p.Geo.Kinds[geoFileKind(name)] && now[name] == hash {
				return diag.New("diagnostic.geo.changed", "GEO data changed during validation")
			}
		}
	}
	if !maps.Equal(now, p.Geo.Before) {
		if !reloadableGeoFiles(now, p.Geo.Before, p.Geo.Kinds) {
			return diag.New("diagnostic.geo.changed", "GEO data changed during validation")
		}
		if err := a.reloadGeo(ctx, m, status, p, raw, deployed.raw, undo, now, p.Geo.Before); err != nil {
			return err
		}
	}
	if err := a.applyProfileReady(ctx, m, status, p, raw, func(client controller.Client, ctx context.Context) (bool, error) {
		return client.ApplyPayload(ctx, deployed.raw)
	}); err != nil {
		return err
	}
	sources, err := mihomo.GeoSources(deployed.raw)
	if err != nil {
		return err
	}
	return a.confirmGeoReload(ctx, m, status, sources, p.Geo.Before)
}
