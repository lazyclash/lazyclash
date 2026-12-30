package mihomo

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
)

const ValidationCopyCommand = "__copy-validation-assets"

// CopyValidationAssets stages the inputs to -t. Only the service account may
// copy a system instance's runtime. Passing two directories also keeps the
// asset names private and independent of the kernel's argument size limit.
func CopyValidationAssets(ctx context.Context, live, dest string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var err error
	if id, set := ctx.Value(executionIdentityKey{}).(executionIdentity); set && os.Geteuid() == 0 {
		cmd := exec.CommandContext(ctx, "/proc/self/exe", ValidationCopyCommand,
			strconv.Itoa(id.uid), strconv.Itoa(id.gid), live, dest)
		cmd.Dir = "/"
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LANG=C"}
		err = runProbe(cmd)
	} else {
		err = copyValidationTree(ctx, live, dest)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return diag.New("diagnostic.geo.copy", "could not copy runtime assets for isolated configuration validation")
	}
	return nil
}

// RunValidationCopy runs only in the disposable copy process. The manager's
// own executable can be root-only. Drop all credentials before even listing
// the runtime, and never open an input on behalf of the child in the parent.
func RunValidationCopy(args []string) error {
	if len(args) != 4 || os.Geteuid() != 0 || !filepath.IsAbs(args[2]) || !filepath.IsAbs(args[3]) {
		return os.ErrInvalid
	}
	uid, errUID := strconv.Atoi(args[0])
	gid, errGID := strconv.Atoi(args[1])
	id := executionIdentity{uid, gid}
	if errUID != nil || errGID != nil || !id.valid() {
		return os.ErrInvalid
	}
	if err := id.dropPrivileges(); err != nil {
		return err
	}
	return copyValidationTree(context.Background(), args[2], args[3])
}

// OpenRoot follows a symlink in its argument. Only walk the directory
// itself, and verify that opening it didn't race a replacement.
func openValidationRoot(path string) (*os.Root, error) {
	named, err := os.Lstat(path)
	if err != nil || !named.IsDir() {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if opened, err := root.Stat("."); err != nil || !os.SameFile(named, opened) {
		root.Close()
		return nil, os.ErrInvalid
	}
	return root, nil
}

func copyValidationTree(ctx context.Context, live, dest string) error {
	src, err := openValidationRoot(live)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := openValidationRoot(dest)
	if err != nil {
		return err
	}
	defer dst.Close()
	return fs.WalkDir(src.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		switch name {
		case ".":
			return nil
		case "cache.db", ".cache":
			// Skip only the live process's top-level caches.
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		switch entry.Type() {
		case os.ModeDir:
			return dst.Mkdir(name, 0700)
		case os.ModeSymlink:
			// The caller rebases and checks the whole chain after the copy.
			target, err := src.Readlink(name)
			if err != nil {
				return err
			}
			return dst.Symlink(target, name)
		case 0:
			return copyValidationFile(ctx, src, dst, name)
		default:
			// Sockets, FIFOs and devices are never validation inputs.
			return nil
		}
	})
}

func copyValidationFile(ctx context.Context, src, dst *os.Root, name string) error {
	info, err := src.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	in, err := src.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	if opened, err := in.Stat(); err != nil || !os.SameFile(info, opened) {
		return os.ErrInvalid
	}
	out, err := dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	// Bound reads to the observed size and check cancellation between chunks.
	for remaining := info.Size(); remaining > 0 && err == nil; {
		if err = ctx.Err(); err != nil {
			break
		}
		var n int64
		n, err = io.CopyN(out, in, min(remaining, 1<<20))
		remaining -= n
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	after, err := in.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return os.ErrInvalid
	}
	return nil
}
