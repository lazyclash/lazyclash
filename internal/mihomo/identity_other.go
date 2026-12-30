//go:build !linux

package mihomo

import (
	"os"
	"os/exec"
)

func setExecutionIdentity(_ *exec.Cmd, _ executionIdentity, _ bool) error { return nil }

func (executionIdentity) dropPrivileges() error { return os.ErrPermission }
