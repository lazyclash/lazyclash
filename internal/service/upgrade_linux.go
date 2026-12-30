package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// The three pre-native releases ran the user core directly. All paths,
// sandboxing, lifecycle hooks and escaping must still match byte for byte.
func (s *Systemd) upgradeDefinition(ctx context.Context, previous bool) (string, string, error) {
	name, err := s.unit()
	if err != nil {
		return "", "", err
	}
	base := filepath.Join(s.Home, "installation")
	if s.Lifecycle != filepath.Join(base, "lazyclash") || !filepath.IsAbs(s.Home) {
		return "", "", errors.New("unexpected lifecycle path during instance upgrade")
	}
	path := filepath.Join(s.UnitDir, name)
	info, err := os.Lstat(path)
	if err != nil {
		return "", "", err
	}
	st := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || int(st.Uid) != os.Geteuid() || st.Nlink != 1 {
		return "", "", errors.New("unsafe service unit during instance upgrade")
	}
	content, err := s.renderDefinition(ctx, filepath.Join(base, "mihomo"), filepath.Join(base, "current", "config.yaml"), filepath.Join(base, "runtime"), false, previous)
	return path, content, err
}

// InspectPrevious checks the loaded unit as well as the file that would
// survive a reboot. It never relaxes Verify for other service operations.
func (s *Systemd) InspectPrevious(ctx context.Context) (Status, error) {
	path, expected, err := s.upgradeDefinition(ctx, true)
	if err != nil {
		return Status{}, err
	}
	if err := verifyFile(path, expected); err != nil {
		return Status{}, err
	}
	status, out, err := s.showProcess(ctx, true)
	if err != nil {
		return Status{}, err
	}
	if err := verifyLoadedDefinition(out, path); err != nil {
		return Status{}, err
	}
	return status, verifyFile(path, expected)
}

// SwitchLauncher replaces only one known definition with the other. Keeping
// the unit at its original path preserves enablement and a running process.
func (s *Systemd) SwitchLauncher(ctx context.Context, previous bool) error {
	path, next, err := s.upgradeDefinition(ctx, previous)
	if err != nil {
		return err
	}
	_, old, err := s.upgradeDefinition(ctx, !previous)
	if err != nil {
		return err
	}
	// A crash between rename and daemon-reload can leave stale manager
	// state. Only rollback may reload such a unit, and only after checking
	// both its origin and one of the exact managed definitions on disk.
	_, out, err := s.showProcess(ctx, true)
	if err != nil {
		return err
	}
	if err := verifyUnitOwner(out, path, previous && old != next); err != nil {
		return err
	}
	if err := verifyFile(path, next); err == nil {
		if systemdProperty(out, "NeedDaemonReload") != "yes" {
			return nil
		}
	} else if err := s.replaceDefinition(path, old, next); err != nil {
		return err
	}
	return s.loadDefinition(ctx, filepath.Base(path), path, next)
}
