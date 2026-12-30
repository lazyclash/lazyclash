package mihomo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/testutil"
)

func TestCopyValidationAssetsIsolatesRuntime(t *testing.T) {
	live, dest := t.TempDir(), t.TempDir()
	t.Setenv("PATH", t.TempDir())
	for _, dir := range []string{".cache", "providers", "providers/empty"} {
		testutil.NoError(t, os.Mkdir(filepath.Join(live, dir), 0700))
	}
	for _, name := range []string{"cache.db", ".cache/busy", "providers/cache.db"} {
		testutil.NoError(t, os.WriteFile(filepath.Join(live, name), []byte("local"), 0600))
	}
	testutil.NoError(t, syscall.Mkfifo(filepath.Join(live, "providers/pipe"), 0600))
	raw := bytes.Repeat([]byte("data"), (1<<19)+1)
	const name = "providers/-provider list"
	testutil.NoError(t, os.WriteFile(filepath.Join(live, name), raw, 0644))
	for link, target := range map[string]string{
		"alias": name, "providers/absolute": filepath.Join(live, name), "missing": "old", "elsewhere": "../outside",
	} {
		testutil.NoError(t, os.Symlink(target, filepath.Join(live, link)))
	}
	testutil.NoError(t, CopyValidationAssets(t.Context(), live, dest))
	for _, name := range []string{"cache.db", ".cache", "providers/pipe"} {
		if _, err := os.Lstat(filepath.Join(dest, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("copied excluded entry %q: %v", name, err)
		}
	}
	for _, name := range []string{"providers/cache.db", "providers/empty"} {
		if _, err := os.Stat(filepath.Join(dest, name)); err != nil {
			t.Error(err)
		}
	}
	for _, link := range []string{"alias", "providers/absolute", "missing", "elsewhere"} {
		target, err := os.Readlink(filepath.Join(live, link))
		testutil.NoError(t, err)
		if got, err := os.Readlink(filepath.Join(dest, link)); err != nil || got != target {
			t.Errorf("link %s changed: %q %v", link, got, err)
		}
	}
	file := filepath.Join(dest, name)
	got, err := os.ReadFile(file)
	testutil.NoError(t, err)
	if !bytes.Equal(got, raw) {
		t.Fatal("multi-chunk copy differs")
	}
	info, err := os.Stat(file)
	testutil.NoError(t, err)
	if info.Mode().Perm() != 0600 {
		t.Fatalf("unexpected private file mode %v", info.Mode())
	}
	testutil.NoError(t, os.WriteFile(file, nil, 0600))
	if got, err := os.ReadFile(filepath.Join(live, name)); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("candidate write changed the live file")
	}
}

func TestCopyValidationAssetsRejectsCollisionAndRedactsErrors(t *testing.T) {
	live, dest := t.TempDir(), t.TempDir()
	const name = "sensitive-filename"
	testutil.NoError(t, os.WriteFile(filepath.Join(live, name), []byte("new"), 0600))
	other := filepath.Join(t.TempDir(), "other")
	testutil.NoError(t, os.WriteFile(other, []byte("old"), 0600))
	testutil.NoError(t, os.Symlink(other, filepath.Join(dest, name)))
	err := CopyValidationAssets(t.Context(), live, dest)
	if d, ok := errors.AsType[*diag.Error](err); !ok || d.Code != "diagnostic.geo.copy" || strings.Contains(err.Error(), name) {
		t.Fatalf("unexpected copy error: %v", err)
	}
	if got, err := os.ReadFile(other); err != nil || string(got) != "old" {
		t.Fatal("overwrote a symlink target")
	}
}

func TestCopyValidationAssetsRejectsLinkedRoots(t *testing.T) {
	live, dest := t.TempDir(), t.TempDir()
	testutil.NoError(t, os.WriteFile(filepath.Join(live, "input"), nil, 0600))
	link := func(dir string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "link")
		testutil.NoError(t, os.Symlink(dir, path))
		return path
	}
	if CopyValidationAssets(t.Context(), link(live), dest) == nil {
		t.Fatal("followed a linked runtime directory")
	}
	if CopyValidationAssets(t.Context(), live, link(dest)) == nil {
		t.Fatal("followed a linked staging directory")
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 0 {
		t.Fatal("wrote to an unverified directory")
	}
}

func TestCopyValidationAssetsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dest := t.TempDir()
	for _, probe := range []context.Context{ctx, WithIdentity(ctx, 65534, 65534)} {
		if err := CopyValidationAssets(probe, "/missing", dest); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled copy accessed the source: %v", err)
		}
	}
}
