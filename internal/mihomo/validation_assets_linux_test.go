package mihomo

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/nelvko/lazyclash/internal/testutil"
)

// Route the test executable's re-exec to the same entry as the product.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == ValidationCopyCommand {
		if RunValidationCopy(os.Args[2:]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRootCopyValidationAssetsUsesServiceIdentity(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires an isolated root environment")
	}
	// The usual testing directories are not traversable by the probe UID.
	dir, err := os.MkdirTemp("/tmp", "lc-assets-")
	testutil.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	testutil.NoError(t, os.Chmod(dir, 0711))
	live, dest := filepath.Join(dir, "live"), filepath.Join(dir, "data")
	testutil.NoError(t, os.Mkdir(live, 0755))
	testutil.NoError(t, os.Mkdir(dest, 0700))
	const nobody = 65534
	testutil.NoError(t, os.Chown(dest, nobody, nobody))
	ctx := WithIdentity(t.Context(), nobody, nobody)
	testutil.NoError(t, os.WriteFile(filepath.Join(live, "public"), []byte("public"), 0644))
	testutil.NoError(t, CopyValidationAssets(ctx, live, dest))
	got, err := os.Stat(filepath.Join(dest, "public"))
	testutil.NoError(t, err)
	if stat := got.Sys().(*syscall.Stat_t); stat.Uid != nobody || stat.Gid != nobody || os.Geteuid() != 0 {
		t.Fatalf("wrong worker or parent credentials: %d:%d parent=%d", stat.Uid, stat.Gid, os.Geteuid())
	}

	testutil.NoError(t, os.Remove(filepath.Join(live, "public")))
	testutil.NoError(t, os.WriteFile(filepath.Join(live, "private"), []byte("private"), 0640))
	if err := CopyValidationAssets(ctx, live, dest); err == nil {
		t.Fatal("worker read root-only contents")
	}
	if _, err := os.Lstat(filepath.Join(dest, "private")); !os.IsNotExist(err) {
		t.Fatalf("unexpected copy of a root-owned file: %v", err)
	}
	testutil.NoError(t, os.Remove(filepath.Join(live, "private")))
	reserved := ^uint32(0)
	for _, id := range []int{0, -1, int(reserved)} {
		for _, probe := range []context.Context{
			WithIdentity(t.Context(), id, nobody),
			WithIdentity(t.Context(), nobody, id),
		} {
			if err := CopyValidationAssets(probe, live, dest); err == nil {
				t.Errorf("accepted invalid UID or GID %d", id)
			}
		}
	}
}
