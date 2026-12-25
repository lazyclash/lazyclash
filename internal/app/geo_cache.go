package app

import (
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
	"github.com/nelvko/lazyclash/internal/store"
)

func (a *App) geoFileOwner() (int, int, error) {
	if s := a.systemService(); s != nil {
		return s.Identity()
	}
	return -1, -1, nil
}

func privateGeoCache(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && info.IsDir() && info.Mode().Perm() == 0700
}

// Explicit preparation of built-in defaults still requires the original
// source tag. Subscription validation only cares about the content.
func cachedGeoHash(dir, name, requiredSource string) string {
	if !privateGeoCache(dir) {
		return ""
	}
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	meta, err := os.Lstat(path + ".sha256")
	if err != nil {
		return ""
	}
	tag, err := store.ReadObserved(path+".sha256", meta, 128)
	if err != nil || len(tag) != 128 || requiredSource != "" && string(tag[:64]) != requiredSource {
		return ""
	}
	if _, err := hex.DecodeString(string(tag)); err != nil {
		return ""
	}
	return string(tag[64:])
}

func cachedGeoMatches(ctx context.Context, dir, file, hash string) bool {
	actual, err := inspectGeoFile(ctx, dir, file, false)
	return err == nil && actual == hash
}

// Try the most recent download first, then other versions of the same
// database. Each digest gets at most one Mihomo probe per validation.
func (c *geoCandidate) reuseCachedGeo(ctx context.Context, dir string, asset geodata.Asset, uid, gid int) bool {
	kind, name := asset.Kind, asset.Filename
	if c.tried == nil {
		c.tried = make(map[string]map[string]bool)
	}
	tried := c.tried[kind]
	if tried == nil {
		tried = make(map[string]bool)
		c.tried[kind] = tried
		for file, hash := range c.inherited {
			if geoFileKind(file) == kind {
				tried[hash] = true
			}
		}
	}
	if !privateGeoCache(dir) {
		return false
	}
	try := func(file, hash string) bool {
		if hash == "" || tried[hash] || ctx.Err() != nil {
			return false
		}
		if err := copyGeoFile(ctx, filepath.Join(dir, file), c.stage, filepath.Join(c.Data, name), hash, uid, gid); err != nil {
			return false
		}
		tried[hash] = true
		c.inherited[name] = hash
		return true
	}
	if try(name, cachedGeoHash(dir, name, "")) {
		return true
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		hash, ok := strings.CutPrefix(entry.Name(), name+".")
		if !ok || len(hash) != 64 || !entry.Type().IsRegular() {
			continue
		}
		if _, err := hex.DecodeString(hash); err == nil && try(entry.Name(), hash) {
			return true
		}
	}
	return false
}

// The common case keeps one file and its source tag. Only a successful
// replacement needs an extra, content-addressed copy of the old version.
func cacheVerifiedGeo(ctx context.Context, dir, path, source, hash string) {
	if len(source) != 64 || store.Dir(dir) != nil || !privateGeoCache(dir) {
		return
	}
	name := filepath.Base(path)
	target := filepath.Join(dir, name)
	if err := os.WriteFile(path+".sha256", []byte(source+hash), 0600); err != nil {
		return
	}
	if prev := cachedGeoHash(dir, name, ""); prev != "" && prev != hash && cachedGeoMatches(ctx, dir, name, prev) {
		if os.Rename(target, target+"."+prev) != nil {
			return
		}
	}
	if ctx.Err() != nil {
		return
	}
	if os.Rename(path, target) == nil && os.Rename(path+".sha256", target+".sha256") == nil {
		_ = os.Remove(target + "." + hash)
	}
}

// A manually installed or independently updated runtime file may never
// have been cached. Preserve it from the private undo copy before it is
// replaced, without modifying the rollback files or waiting on downloads.
func (a *App) cacheDisplacedGeo(ctx context.Context, undo string, c *geoCandidate) {
	dir := filepath.Join(a.Home, ".geo-cache")
	for _, asset := range geodata.Defaults() {
		if c.tried[asset.Kind] == nil {
			continue
		}
		for name, hash := range c.Before {
			if geoFileKind(name) != asset.Kind || c.After[name] == hash {
				continue
			}
			if store.Dir(dir) != nil || !privateGeoCache(dir) {
				return
			}
			filename := asset.Filename + "." + hash
			if cachedGeoMatches(ctx, dir, filename, hash) ||
				cachedGeoHash(dir, asset.Filename, "") == hash && cachedGeoMatches(ctx, dir, asset.Filename, hash) {
				continue
			}
			if actual, err := inspectGeoFile(ctx, undo, name, true); err == nil && actual == hash {
				_ = copyGeoFile(ctx, filepath.Join(undo, name), undo, filepath.Join(dir, filename), hash, -1, -1)
			}
		}
	}
}

var builtinGeoSources, _ = mihomo.GeoSources([]byte("{}"))

// Never publish files from an inactive validation into the running core.
// Custom downloads have no upstream digest, so check their format after
// Mihomo has accepted the complete configuration.
func (a *App) rememberCustomGeo(ctx context.Context, c *geoCandidate) {
	for _, asset := range geodata.Defaults() {
		source := c.Sources[asset.Kind]
		if source == builtinGeoSources[asset.Kind] {
			continue
		}
		for name, hash := range c.After {
			if geoFileKind(name) == asset.Kind && c.inherited[name] != hash {
				a.cacheCustomGeo(ctx, c, asset, name, hash)
				break
			}
		}
	}
}

func (a *App) cacheCustomGeo(ctx context.Context, c *geoCandidate, asset geodata.Asset, name, hash string) {
	// Copy and verify outside the service-writable directory. An unavailable
	// cache must never block selection of a usable subscription.
	if c.downloadKind != asset.Kind {
		unlock, err := store.TryLockFile(ctx, a.Home, ".geo-"+asset.Kind+".lock")
		if err != nil {
			return
		}
		defer unlock()
	}
	private := filepath.Join(c.stage, asset.Filename)
	if copyGeoFile(ctx, filepath.Join(c.Data, name), c.stage, private, hash, -1, -1) != nil {
		return
	}
	defer os.Remove(private)
	if actual, err := inspectGeoFile(ctx, c.stage, asset.Filename, true); err != nil || actual != hash {
		return
	}
	cacheVerifiedGeo(ctx, filepath.Join(a.Home, ".geo-cache"), private, c.Sources[asset.Kind], hash)
}
