//go:build !linux

package shellproxy

import (
	"context"
	"fmt"
	"os"
)

func (m *Manager) StartSubshell(context.Context, string, uint64) error {
	_, err := callerIdentity()
	return err
}

func canStartBash(string) bool { return false }

func (m *Manager) StartTemporaryBash(context.Context, Endpoint) error {
	_, err := callerIdentity()
	return err
}

func callerIdentity() (Identity, error) {
	return Identity{}, fmt.Errorf("terminal proxy integration requires Linux with /proc and an interactive Bash, Zsh or Fish")
}
func launcherShell() (int, uint64, bool)           { return 0, 0, false }
func attachIdentity(string, int) (Identity, error) { return callerIdentity() }
func ownerAlive(Identity) bool                     { return false }
func owned(os.FileInfo) bool                       { return true }
