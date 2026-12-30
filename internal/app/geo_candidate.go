package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

type geoCandidate struct {
	Data          string
	Before, After map[string]string          // Runtime filenames, including case and MMDB aliases, to content hashes.
	Sources       map[string]string          // Configured download addresses, independent of installed bytes.
	takeover      map[string]bool            // Verified default files to publish even when the bytes match.
	inherited     map[string]string          // Local files already supplied to this probe.
	tried         map[string]map[string]bool // Content hashes already tested per database.
	downloadKind  string
	endDownload   func(context.Context, bool)
	stage         string
	release       func() // Keeps recovery from removing a live, unlocked validation.
	assetFreeSHA  string // For the exact validation input, never a list of private paths.
}

func (c *geoCandidate) filesChanged() bool {
	return len(c.takeover) != 0 || !maps.Equal(c.Before, c.After)
}

// Recording a source for a manual file and backing up the original must
// agree, including when an explicit default download matched it exactly.
func (c *geoCandidate) replaces(name string) bool {
	return c.takeover[name] || c.Before[name] != c.After[name]
}

// A URL-only change must not turn an untracked local file into a managed
// download. Its first actual replacement still needs a permanent backup.
func (c *geoCandidate) recordedSources(previous map[string]string) map[string]string {
	sources := maps.Clone(c.Sources)
	for name := range c.Before {
		if kind := geoFileKind(name); previous[kind] == "" && !c.replaces(name) {
			delete(sources, kind)
		}
	}
	return sources
}

func (c *geoCandidate) Close() {
	if c != nil {
		c.finishDownload(context.Background(), false)
		_ = os.RemoveAll(c.stage)
		if c.release != nil {
			c.release()
			c.release = nil
		}
	}
}

func geoFileKind(name string) string {
	switch {
	case strings.EqualFold(name, "Country.mmdb"), strings.EqualFold(name, "geoip.db"), strings.EqualFold(name, "geoip.metadb"):
		return "mmdb"
	case strings.EqualFold(name, "GeoIP.dat"):
		return "geoip"
	case strings.EqualFold(name, "GeoSite.dat"):
		return "geosite"
	case strings.EqualFold(name, "ASN.mmdb"):
		return "asn"
	}
	return ""
}

const geoStagePrefix = ".validate-geo-"
const geoStageOwner = "lazyclash isolated validation v1\n"

// Staging is serialized by the management lock. Background checks hold a
// separate lock on the owner marker which the OS drops on process exit.
func (a *App) cleanGeoCandidates() error {
	items, err := os.ReadDir(a.Home)
	if err != nil {
		return err
	}
	for _, item := range items {
		if !item.IsDir() || !strings.HasPrefix(item.Name(), geoStagePrefix) {
			continue
		}
		dir := filepath.Join(a.Home, item.Name())
		f, err := os.OpenFile(filepath.Join(dir, "owner"), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(geoStageOwner)) {
			f.Close()
			continue
		}
		if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
			f.Close()
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(f, int64(len(geoStageOwner))+1))
		f.Close()
		if err == nil && string(raw) == geoStageOwner {
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
		}
	}
	return nil
}

// prepareGeoCandidate validates against private bytes. Its caller either
// discards them (for a preview) or publishes precisely the files -t used.
func (a *App) prepareGeoCandidate(ctx context.Context, bin string, cfg []byte) (*geoCandidate, error) {
	c, err := a.stageGeoCandidate(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := a.validateGeoCandidate(ctx, bin, cfg, c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (a *App) stageGeoCandidate(ctx context.Context, cfg []byte) (*geoCandidate, error) {
	sources, err := mihomo.GeoSources(cfg)
	if err != nil {
		return nil, err
	}
	_, _, live := a.paths()
	before, err := hashGeoFiles(ctx, live)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(a.Home, geoStagePrefix)
	if err != nil {
		return nil, err
	}
	c := &geoCandidate{stage: stage, Data: filepath.Join(stage, "data"), Before: before, Sources: sources}
	ready := false
	defer func() {
		if !ready {
			c.Close()
		}
	}()
	if err := os.WriteFile(filepath.Join(stage, "owner"), []byte(geoStageOwner), 0600); err != nil {
		return nil, err
	}
	if err := os.Mkdir(c.Data, 0700); err != nil {
		return nil, err
	}
	if err := a.systemRuntime(c.Data); err != nil {
		return nil, err
	}
	if err := a.systemDirectory(stage); err != nil {
		return nil, err
	}
	probe, err := a.executionContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := mihomo.CopyValidationAssets(probe, live, c.Data); err != nil {
		return nil, err
	}
	if err := prepareValidationLinks(live, c.Data); err != nil {
		return nil, err
	}
	// Check the copied MMDB records while hashing the same bytes. Keep
	// even corrupt files in the comparison until the copy is accounted for.
	rejected := make(map[string]bool)
	copied, err := scanGeoFiles(ctx, c.Data, true, rejected)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(copied, before) {
		return nil, diag.New("diagnostic.geo.changed", "GEO data changed during validation")
	}
	// A corrupt unused database must not block MATCH-only profiles. Let -t
	// reacquire a corrupt inherited MMDB only when the candidate needs it.
	for name := range rejected {
		if err := os.Remove(filepath.Join(c.Data, name)); err != nil {
			return nil, err
		}
		delete(copied, name)
	}
	c.inherited = copied
	ready = true
	return c, nil
}

func (a *App) validateGeoCandidate(ctx context.Context, bin string, cfg []byte, c *geoCandidate) error {
	defer c.finishDownload(ctx, false) // Even on failure, release before taking the instance lock again.
	if err := a.validateGeoCandidateConfig(ctx, bin, cfg, c); err != nil {
		return err
	}
	var err error
	c.After, err = inspectGeoFiles(ctx, c.Data, true)
	if err == nil {
		a.rememberCustomGeo(ctx, c)
		c.finishDownload(ctx, true)
	}
	return err
}

// Use the same candidate-relative configuration for the incoming core and
// any second pass that checks whether rollback can use these exact files.
func (a *App) validateGeoCandidateConfig(ctx context.Context, bin string, cfg []byte, c *geoCandidate) error {
	_, _, live := a.paths()
	allowed := make(map[string]bool)
	raw, assets, managed, err := mihomo.CandidateConfig(cfg, live, allowed)
	if err != nil {
		return err
	}
	c.assetFreeSHA = ""
	if len(assets) == 0 {
		c.assetFreeSHA = digest(cfg)
	}
	config := filepath.Join(c.stage, "config.yaml")
	if err := os.WriteFile(config, raw, 0600); err != nil {
		return err
	}
	if err := a.systemFile(config, 0640); err != nil {
		return err
	}
	c.tried = nil
	ctx = mihomo.WithCandidateGeo(ctx, managed, func(ctx context.Context, asset geodata.Asset, report func(download.Progress)) (bool, error) {
		reused, err := a.prepareCandidateAsset(ctx, c, asset, report)
		if err != nil || reused || c.Sources[asset.Kind] == builtinGeoSources[asset.Kind] {
			return reused, err
		}
		// No local copy could satisfy this rule. Let Mihomo fetch just this
		// custom file, with its original URL and its own download semantics.
		allowed[asset.Kind] = true
		delete(managed, asset.Filename)
		raw, _, _, err := mihomo.CandidateConfig(cfg, live, allowed)
		if err != nil {
			return false, err
		}
		return false, os.WriteFile(config, raw, 0600)
	})
	return a.validateBinaryConfig(ctx, bin, config, c.Data)
}

// Rebase links to the original runtime before checking chains, since an
// earlier link can refer to a later one.
func prepareValidationLinks(live, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	var links []string
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type() != os.ModeSymlink {
			return nil
		}
		target, err := root.Readlink(path)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) {
			rel, err := filepath.Rel(live, target)
			if err != nil || !filepath.IsLocal(rel) {
				return invalidValidationLink()
			}
			target, err = filepath.Rel(filepath.Dir(path), rel)
			if err != nil {
				return err
			}
			if err := root.Remove(path); err != nil {
				return err
			}
			if err := root.Symlink(target, path); err != nil {
				return err
			}
		}
		links = append(links, path)
		return nil
	})
	if err != nil {
		return err
	}
	for _, link := range links {
		_, err := root.Stat(link)
		if errors.Is(err, fs.ErrNotExist) {
			// The target may be an optional asset from a previous profile. The
			// candidate must still fail if Mihomo tries to open the missing input.
			if err := root.Remove(link); err != nil {
				return err
			}
		} else if err != nil {
			return invalidValidationLink()
		}
	}
	return nil
}

func invalidValidationLink() error {
	return diag.New("diagnostic.geo.assetLink", "a runtime asset link cannot be resolved inside the isolated validation directory")
}

func hashGeoFiles(ctx context.Context, data string) (map[string]string, error) {
	return inspectGeoFiles(ctx, data, false)
}

func inspectGeoFiles(ctx context.Context, data string, verify bool) (map[string]string, error) {
	return scanGeoFiles(ctx, data, verify, nil)
}

// Only a new staging directory may discard inherited invalid databases.
// Completed candidates and live installation checks must fail on any error.
func scanGeoFiles(ctx context.Context, data string, verify bool, rejected map[string]bool) (map[string]string, error) {
	root, err := os.OpenRoot(data)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	hashes := make(map[string]string)
	for _, entry := range entries {
		name := entry.Name()
		kind := geoFileKind(name)
		if kind == "" {
			continue
		}
		hash, err := inspectGeoFile(ctx, data, name, verify && (kind == "mmdb" || kind == "asn"))
		if rejected != nil && errors.Is(err, errInvalidGeoMMDB) {
			rejected[name] = true
			hash, err = inspectGeoFile(ctx, data, name, false)
		}
		if err != nil {
			return nil, err
		}
		hashes[name] = hash
	}
	return hashes, ctx.Err()
}

var errInvalidGeoDAT = errors.New("invalid GEO database entries")

var errInvalidGeoMMDB = diag.New("diagnostic.geo.mmdb", "invalid or oversized GEO MaxMind database")

// GEO files are direct children of a directory anchored by the private
// installation or stage parent. Reject the final symlink at open time.
func inspectGeoFile(ctx context.Context, dir, name string, verify bool) (string, error) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return "", diag.New("diagnostic.geo.file", "GEO assets must be regular files without links")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || stat.Nlink != 1 {
		return "", diag.New("diagnostic.geo.file", "GEO assets must be regular files without links")
	}
	h := sha256.New()
	reader := contextReader{ctx, f}
	if verify {
		// The core may report success after downloading an invalid MMDB on
		// its second initialization attempt. Open these bytes independently.
		raw, err := reader.readDatabase(info.Size(), h)
		if err != nil {
			return "", err
		}
		kind := geoFileKind(name)
		if kind == "geosite" || kind == "geoip" {
			if !geodata.ValidDAT(ctx, kind, raw) {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				return "", errInvalidGeoDAT
			}
		} else if !geodata.ValidMMDB(ctx, kind, raw) {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", errInvalidGeoMMDB
		}
	} else if _, err := io.Copy(h, reader); err != nil {
		return "", err
	}
	now, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !now.ModTime().Equal(info.ModTime()) || now.Size() != info.Size() {
		return "", diag.New("diagnostic.geo.changed", "GEO data changed during validation")
	}
	return hex.EncodeToString(h.Sum(nil)), ctx.Err()
}

// The regular file has a bounded, known size. Read into one allocation
// and probe past the end to detect concurrent growth.
func (r contextReader) readDatabase(size int64, sum io.Writer) ([]byte, error) {
	if size < 0 || size > 256<<20 {
		return nil, errInvalidGeoMMDB
	}
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	raw := make([]byte, size+1)
	n, err := io.ReadFull(io.TeeReader(r, sum), raw)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	if int64(n) != size {
		return nil, diag.New("diagnostic.geo.changed", "GEO data changed during validation")
	}
	return raw[:n], nil
}
