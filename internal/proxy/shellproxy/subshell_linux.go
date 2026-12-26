//go:build linux

package shellproxy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
)

const temporaryBash = "/bin/bash"

// Only offer a fresh shell on an interactive terminal owned by the caller.
// In particular, permission to run lazyclash through sudo must never confer
// permission to start a privileged shell.
func canStartBash(shell string) bool {
	if os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() ||
		os.Getenv("SUDO_UID") != "" || os.Geteuid() == 0 && !ManualShell(shell) ||
		!term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) ||
		unix.Access(temporaryBash, unix.X_OK) != nil {
		return false
	}
	parent := os.Getppid()
	info, err := os.Stat("/proc/" + strconv.Itoa(parent))
	if err != nil || !owned(info) {
		return false
	}
	self, err := process.ReadStat(0)
	if err != nil || self.TTY == 0 {
		return false
	}
	caller, err := process.ReadStat(parent)
	return err == nil && self.TTY == caller.TTY && self.SessionID == caller.SessionID
}

// StartTemporaryBash uses the same request, hook and acknowledgment protocol
// as an installed shell. Only the new Bash can claim the request. It never
// loads or edits the user's startup files.
func (m *Manager) StartTemporaryBash(ctx context.Context, endpoint Endpoint) error {
	parent, err := m.currentOwner()
	if err == nil || !canStartBash(parent.Shell) {
		return errors.New("terminal session changed")
	}
	if err := validEndpoint(endpoint, true); err != nil {
		return err
	}
	self, err := process.ReadStat(0)
	if err != nil {
		return err
	}
	child, err := shellIdentity(os.Getpid(), "bash", self)
	if err != nil {
		return err
	}
	release, err := m.stateLockContext(ctx)
	if err != nil {
		return err
	}
	defer release()
	rc, err := m.temporaryBashRC()
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	p := pendingRecord{Owner: child, Temporary: true, Enabled: true, Endpoint: endpoint, Revision: 1, UpdatedAt: time.Now().UTC()}
	if err := jsonFile(m.pendingPath(child), p); err != nil {
		return err
	}
	// The state lock is close-on-exec. No publisher can collect the pending
	// request while this process still has the lazyclash executable image.
	fd := rc.Fd()
	if _, err = unix.FcntlInt(fd, unix.F_SETFD, 0); err == nil {
		path := fmt.Sprintf("/proc/self/fd/%d", fd)
		err = syscall.Exec(temporaryBash, []string{"bash", "--noprofile", "--rcfile", path, "-i"}, os.Environ())
	}
	return errors.Join(err, os.Remove(m.pendingPath(child)))
}

// Pass the embedded hook through an unlinked private file. Bash opens its
// own reader before executing the first line, which closes the inherited fd.
func (m *Manager) temporaryBashRC() (*os.File, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	script, err := renderIntegrationScript("bash.sh", "bash", exe)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(m.StateDir, ".bash-*")
	if err != nil {
		return nil, err
	}
	// The hook normally returns to the file that sourced it. Give it a
	// function scope so we can detect an early return before the first prompt.
	if err = os.Remove(f.Name()); err == nil {
		_, err = fmt.Fprintf(f, `exec %d<&-
unset __lazyclash_pid __lazyclash_dir __lazyclash_applied
__lc_start() {
%s
}
if ! __lc_start || [ "${__lazyclash_applied:-0}" != 1 ]; then
    echo 'Terminal proxy setup failed.' >&2
    exit 1
fi
unset -f __lc_start
`, f.Fd(), script)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// StartSubshell replaces the restored TUI process, leaving the calling
// shell's environment and job control intact. Exec preserves the PID and
// start time, so the normal startup hook can claim this exact request.
func (m *Manager) StartSubshell(ctx context.Context, namespace string, revision uint64) error {
	owner, err := m.currentOwner()
	if err != nil {
		return err
	}
	self, err := process.ReadStat(0)
	if err != nil {
		return err
	}
	ns, err := process.NamespaceID(0, process.PIDNamespace)
	if err != nil {
		return err
	}
	if ns != owner.PIDNamespace || uint64(self.TTY) != owner.TTY || !term.IsTerminal(os.Stdin.Fd()) {
		return errors.New("terminal session changed")
	}
	child := owner
	child.PID = os.Getpid()
	child.Start = strconv.FormatUint(self.StartTicks, 10)
	// Both locks close on exec. Keep the installation and pending request
	// stable until the new process image can be recognized by session GC.
	unlock, err := m.lockInstaller()
	if err != nil {
		return err
	}
	defer unlock()
	release, err := m.stateLockContext(ctx)
	if err != nil {
		return err
	}
	defer release()
	if err := m.prepareSubshell(owner, child, namespace, revision); err != nil {
		return err
	}
	// Use the verified shell image, never $SHELL, PATH or command text.
	exe := fmt.Sprintf("/proc/%d/exe", owner.PID)
	err = syscall.Exec(exe, []string{owner.Shell, "-i"}, os.Environ())
	return errors.Join(err, os.Remove(m.pendingPath(child)))
}

func (m *Manager) prepareSubshell(owner, child Identity, namespace string, revision uint64) error {
	p, err := m.readPending(owner)
	if err != nil {
		return err
	}
	if !p.Enabled || p.Origin != nil || p.Revision != revision || p.Endpoint.Namespace != namespace {
		return errors.New("terminal proxy request changed")
	}
	if err := validEndpoint(p.Endpoint, true); err != nil {
		return err
	}
	installed, err := m.Installation(owner.Shell)
	if err != nil {
		return err
	}
	if !installed || !m.isOwnerAlive(owner) {
		return errors.New("shell integration changed")
	}
	p.Origin, p.Owner = &owner, child
	return jsonFile(m.pendingPath(child), p)
}
