package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// RemoveCore removes an explicitly stopped, disabled installation. Profiles,
// subscription sources and user preferences live outside this tree and remain
// available for a later installation. Removal never implicitly stops a core.
func (a *App) RemoveCore(ctx context.Context) error {
	return a.removeCore(ctx, nil)
}

// RemoveInstalledCore removes the installation shown when the user reviewed the action.
func (a *App) RemoveInstalledCore(ctx context.Context, observed RuntimeSettings) error {
	return a.removeCore(ctx, &observed.installationID)
}

func (a *App) removeCore(ctx context.Context, observedID *string) error {
	return a.lockedAfterRecovery(ctx, func(removedID string) error {
		if removedID != "" {
			if observedID != nil && *observedID != removedID {
				return removalSelectionChanged()
			}
			return nil
		}
		if err := a.requireService(); err != nil {
			return err
		}
		m, _, err := a.load()
		if err != nil {
			return err
		}
		if observedID != nil && *observedID != m.ID {
			return removalSelectionChanged()
		}
		registration, err := a.Service.Registration()
		if err != nil {
			return err
		}
		if registration.Identity == "" {
			return os.ErrNotExist
		}
		if err := a.checkRemovableService(ctx); err != nil {
			return err
		}
		j, err := a.prepareRemoval(ctx, m, registration)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := a.saveRemoval(j, nil)
		if err != nil {
			return err
		}
		return a.unregisterAndRetire(ctx, j, raw)
	})
}

func removalSelectionChanged() error {
	return diagnostic.New("diagnostic.removal.installationChanged", "reopen the core details to confirm the current installation before uninstalling")
}

func (a *App) checkRemovableService(ctx context.Context) error {
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return err
	}
	if !serviceStopped(status) {
		return diagnostic.New("diagnostic.removal.stopFirst", "stop the managed core before uninstalling; the service is running or changing state")
	}
	if status.Enabled || strings.HasPrefix(status.EnableState, "enabled") {
		return diagnostic.New("diagnostic.removal.disableFirst", "open lazyclash and turn off Start on Boot in Settings → Core Management before uninstalling")
	}
	return nil
}

func (a *App) removalTree(owner manifest, staleSocket os.FileInfo) (map[string]string, error) {
	base := filepath.Join(a.Home, "installation")
	tree, err := installationTreeWithSocket(base, staleSocket)
	if err != nil {
		return nil, err
	}
	target := strings.TrimPrefix(tree["current"], "symlink:")
	if !generationName.MatchString(target) || tree[target+"/config.yaml"] != "file:"+owner.SHA ||
		tree["mihomo"] != "file:"+owner.BinarySHA || tree[service.InstanceFile] == "" {
		return nil, removalChanged()
	}
	expected := ""
	if staleSocket != nil {
		expected = "control socket"
	}
	if tree[filepath.Join("runtime", mihomo.ControlSocketName)] != expected {
		return nil, diagnostic.New("diagnostic.settings.socketOccupied", "the Unix socket path already exists and does not belong to this listener")
	}
	record, err := service.ReadInstance(base)
	if err != nil || record.ID != owner.ID || record.Backend != owner.Backend {
		return nil, errors.New("installation identity changed before removal")
	}
	for path, kind := range tree {
		switch {
		case path == "." || path == "mihomo" || path == "current" || path == "runtime" || path == "generations" || strings.HasPrefix(path, "runtime/"):
		case path == "lazyclash" && owner.LifecycleSHA != "" && kind == "file:"+owner.LifecycleSHA:
		case path == service.InstanceFile:
			// Checked above along with the generation history identity.
		case path == generationHistoryFile:
			_, raw, err := a.readGenerationHistory(base, record)
			if err != nil || raw == nil || kind != "file:"+digest(raw) {
				return nil, removalChanged()
			}
		case generationName.MatchString(path) && kind == "directory":
			raw, err := store.Read(filepath.Join(base, path, "manifest.json"))
			if err != nil {
				return nil, err
			}
			var m manifest
			if tree[path+"/manifest.json"] != "file:"+digest(raw) || json.Unmarshal(raw, &m) != nil || m.ID != owner.ID || m.Service != owner.Service || m.Backend != owner.Backend ||
				tree[path+"/config.yaml"] != "file:"+m.SHA || !generationRecipeSourceInTree(tree, filepath.Join(base, path), path, m, false) {
				return nil, diagnostic.New("diagnostic.removal.foreignGeneration", "installation contains a changed or foreign configuration generation; files preserved")
			}
		case generationName.MatchString(filepath.Dir(path)) &&
			(filepath.Base(path) == "manifest.json" || filepath.Base(path) == "config.yaml" || filepath.Base(path) == generationRecipeSourceFile) &&
			strings.HasPrefix(kind, "file:"):
		default:
			return nil, diagnostic.New("diagnostic.removal.unexpectedFiles", "installation contains unexpected files; preserve them before uninstalling")
		}
	}
	return tree, nil
}
