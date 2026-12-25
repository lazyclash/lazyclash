package app

import (
	"context"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

type GeoFileState string

const (
	GeoMissing   GeoFileState = "missing"
	GeoReady     GeoFileState = "ready"
	GeoInvalid   GeoFileState = "invalid"
	GeoUntracked GeoFileState = "untracked"
)

// GeoFile describes the deployed database, not the last subscription preview.
// URLs and their fingerprints stay inside the instance.
type GeoFile struct {
	Filename      string
	DefaultSource bool
	Size          int64
	State         GeoFileState
}

// GeoInventory checks the four database families only on demand. A full DAT
// verification is too expensive for the background dashboard refresh.
func (a *App) GeoInventory(ctx context.Context) ([]GeoFile, error) {
	var files []GeoFile
	err := a.locked(ctx, func() error {
		m, deployed, err := a.loadCurrent()
		if err != nil {
			return err
		}
		sources, err := mihomo.GeoSources(deployed.raw)
		if err != nil {
			return err
		}
		defaults, err := mihomo.GeoSources([]byte("{}"))
		if err != nil {
			return err
		}
		_, _, live := a.paths()
		entries, err := os.ReadDir(live)
		if err != nil {
			return err
		}
		for _, asset := range geodata.Defaults() {
			kind := asset.Kind
			file := GeoFile{Filename: asset.Filename, DefaultSource: sources[kind] == defaults[kind], State: GeoMissing}
			for _, entry := range entries {
				if geoFileKind(entry.Name()) != kind {
					continue
				}
				// ReadDir is sorted. Use the first alias just like Mihomo.
				info, err := entry.Info()
				if err != nil || !info.Mode().IsRegular() {
					file.State = GeoInvalid
					break
				}
				file.Size = info.Size()
				if sources[kind] != m.GeoSources[kind] {
					file.State = GeoUntracked
					break
				}
				if file.DefaultSource {
					err = geodata.Validate(ctx, kind, filepath.Join(live, entry.Name()))
				} else {
					_, err = inspectGeoFile(ctx, live, entry.Name(), true)
				}
				file.State = GeoReady
				if err != nil {
					file.State = GeoInvalid
				}
				break
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			files = append(files, file)
		}
		return nil
	})
	return files, err
}
