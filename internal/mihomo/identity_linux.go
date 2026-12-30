//go:build linux

package mihomo

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/nelvko/lazyclash/internal/diag"
)

func setExecutionIdentity(cmd *exec.Cmd, identity executionIdentity, set bool) error {
	if os.Geteuid() != 0 {
		return nil
	}
	if !set || !identity.valid() {
		return diag.New("diagnostic.executable.rootIdentity", "refusing to execute Mihomo as root; a dedicated service account is required")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(identity.uid), Gid: uint32(identity.gid), Groups: []uint32{}}}
	// A service probe should not inherit root's home or environment credentials.
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=/nonexistent", "LANG=C"}
	cmd.Dir = "/"
	return nil
}

// Use syscall's process-wide credential changes so every Go thread loses
// root and supplementary groups before any runtime file is opened.
func (id executionIdentity) dropPrivileges() error {
	if err := syscall.Setgroups(nil); err != nil {
		return err
	}
	if err := syscall.Setresgid(id.gid, id.gid, id.gid); err != nil {
		return err
	}
	return syscall.Setresuid(id.uid, id.uid, id.uid)
}
