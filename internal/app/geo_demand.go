package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/store"
)

func (c *geoCandidate) finishDownload(ctx context.Context, accepted bool) {
	if c.endDownload != nil {
		c.endDownload(ctx, accepted)
		c.endDownload = nil
		c.downloadKind = ""
	}
}

// Never wait for one database while holding a lock for another. Different
// profiles may request the same two databases in opposite orders.
func (a *App) prepareCandidateAsset(ctx context.Context, c *geoCandidate, asset geodata.Asset, report func(download.Progress)) (reused bool, err error) {
	c.finishDownload(ctx, c.downloadKind != asset.Kind)
	uid, gid, err := a.geoFileOwner()
	if err != nil {
		return false, err
	}
	// The core may have removed a broken database, or been interrupted
	// before doing so. Never let an earlier alias shadow the replacement.
	entries, err := os.ReadDir(c.Data)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if geoFileKind(e.Name()) == asset.Kind {
			if !e.Type().IsRegular() {
				return false, diag.New("diagnostic.geo.file", "GEO assets must be regular files without links")
			}
			if err := os.Remove(filepath.Join(c.Data, e.Name())); err != nil {
				return false, err
			}
		}
	}
	name := asset.Filename
	cache := filepath.Join(a.Home, ".geo-cache")
	source := c.Sources[asset.Kind]
	// Serialize only this database. A waiter rechecks the verified
	// cache after the writer finishes, or takes over if the writer canceled.
	// Never hold this lock while reacquiring the instance lock.
	lock := ".geo-" + asset.Kind + ".lock"
	unlock, err := store.TryLockFile(ctx, a.Home, lock)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		// A background download must not hold up another subscription
		// that can already use a local version. Copies are hash-checked.
		if c.reuseCachedGeo(ctx, cache, asset, uid, gid) {
			return true, nil
		}
		if report != nil {
			p := download.Progress{Stage: "geodata", Detail: name}
			if source == builtinGeoSources[asset.Kind] {
				prefs, _ := a.ReadPreferences(ctx)
				p.Method = prefs.Network.Normalized().Method
			}
			report(p)
		}
		unlock, err = store.LockFile(ctx, a.Home, lock)
	}
	if err != nil {
		return false, err
	}
	if c.reuseCachedGeo(ctx, cache, asset, uid, gid) {
		unlock()
		return true, nil
	}
	if err := ctx.Err(); err != nil {
		unlock()
		return false, err
	}
	// Keep the reservation until the file can be cached, another family
	// is needed or we exit. A custom transfer happens in the next probe.
	c.downloadKind = asset.Kind
	c.endDownload = func(context.Context, bool) { unlock() }
	if source != builtinGeoSources[asset.Kind] {
		return false, nil
	}
	prefs, err := a.ReadPreferences(ctx)
	if err != nil {
		return false, err
	}
	cfg := prefs.Network.Normalized()
	progress := func(p download.Progress) {
		if report != nil {
			p.Stage, p.Detail, p.Method = "geodata", name, cfg.Method
			report(p)
		}
	}
	path := filepath.Join(c.stage, name)
	fetch := a.DownloadGeo
	if fetch == nil {
		fetch = geodata.Download
	}
	if err := fetch(ctx, asset.Kind, path, cfg, progress); err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, geoDownloadFailure(name, err)
	}
	hash, err := fileDigest(path)
	if err != nil {
		return false, err
	}
	if err := copyGeoForSwitch(ctx, c.stage, c.stage, c.Data, name, hash, uid, gid); err != nil {
		return false, err
	}
	// A correct checksum does not imply that the requested category exists.
	// Don't evict a working copy if the core rejects the new database.
	c.endDownload = func(ctx context.Context, accepted bool) {
		if accepted {
			cacheVerifiedGeo(ctx, cache, path, source, hash)
		}
		_ = os.Remove(path)
		unlock()
	}
	return false, nil
}

// Persist only fixed file labels, failure categories and HTTP status codes.
func geoDownloadFailure(name string, err error) error {
	var network *download.Error
	var d *diag.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return diag.New("diagnostic.config.geoDownloadTimeout", "downloading %s timed out", name)
	case errors.As(err, &network):
		if network.StatusCode > 0 {
			return diag.New("diagnostic.config.geoHTTP", "could not download %s (HTTP %d)", name, network.StatusCode)
		}
		switch network.Kind {
		case "timeout":
			return diag.New("diagnostic.config.geoDownloadTimeout", "downloading %s timed out", name)
		case "DNS lookup":
			return diag.New("diagnostic.config.geoDNS", "could not resolve the download host for %s", name)
		case "proxy connection":
			return diag.New("diagnostic.config.geoProxy", "proxy connection failed while downloading %s", name)
		case "TLS certificate", "TLS handshake":
			return diag.New("diagnostic.config.geoTLS", "TLS verification failed while downloading %s", name)
		}
	case errors.As(err, &d):
		switch d.Code {
		case "diagnostic.geo.seedChecksum", "diagnostic.geo.seedMismatch", "diagnostic.geo.seedSize",
			"diagnostic.geo.seedCountry", "diagnostic.geo.seedASN", "diagnostic.geo.seedIP", "diagnostic.geo.seedSite":
			return diag.New("diagnostic.config.geoIntegrity", "%s failed checksum or format validation", name)
		}
	}
	return diag.New("diagnostic.config.geoDownload", "could not download %s; check the download method", name)
}
