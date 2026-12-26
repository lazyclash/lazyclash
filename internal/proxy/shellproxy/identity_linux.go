//go:build linux

package shellproxy

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
)

func identity(pid int) (Identity, error) {
	var result Identity
	if pid <= 1 {
		return result, fmt.Errorf("cannot identify an interactive shell")
	}
	base := "/proc/" + strconv.Itoa(pid)
	info, err := os.Stat(base)
	if err != nil {
		return result, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return result, fmt.Errorf("shell belongs to another user")
	}
	proc, err := process.ReadStat(pid)
	if err != nil {
		return result, err
	}
	if proc.TTY == 0 {
		return result, fmt.Errorf("shell has no controlling terminal")
	}
	executable, err := os.Readlink(base + "/exe")
	if err != nil {
		return result, err
	}
	shell := filepath.Base(strings.TrimSuffix(executable, " (deleted)"))

	command, err := os.ReadFile(base + "/cmdline")
	if err != nil {
		return result, err
	}
	if !interactiveInvocation(shell, strings.Split(strings.TrimSuffix(string(command), "\x00"), "\x00")) {
		return result, fmt.Errorf("calling shell is not an interactive session")
	}
	input, err := unix.Open(base+"/fd/0", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return result, fmt.Errorf("cannot inspect calling shell terminal: %w", err)
	}
	isTerminal := term.IsTerminal(uintptr(input))
	_ = unix.Close(input)
	if !isTerminal {
		return result, fmt.Errorf("calling shell standard input is not a terminal")
	}
	if !installerShell(shell) {
		if shell == "dash" || shell == "nu" {
			result.Shell = shell
		}
		return result, fmt.Errorf("%w: %s", errUnsupportedShell, shell)
	}
	return shellIdentity(pid, shell, proc)
}

func shellIdentity(pid int, shell string, proc process.Stat) (Identity, error) {
	boot, err := process.BootID()
	if err != nil {
		return Identity{}, err
	}
	namespace, err := process.NamespaceID(pid, process.PIDNamespace)
	if err != nil {
		return Identity{}, err
	}
	return Identity{UID: os.Getuid(), PID: pid, Start: strconv.FormatUint(proc.StartTicks, 10), BootID: boot, TTY: uint64(proc.TTY), Shell: shell, PIDNamespace: namespace}, nil
}

func interactiveInvocation(shell string, args []string) bool {
	if len(args) == 0 {
		return false
	}
	// Without -i these shells become noninteractive when given a command or a
	// script. A normal login/non-login invocation with terminal stdin is allowed.
	interactive := false
	forceNoninteractive := false
	skip := false
	for index, arg := range args[1:] {
		if skip {
			skip = false
			continue
		}
		if arg == "--interactive" {
			interactive = true
			continue
		}
		if shell == "nu" {
			if arg == "--commands" || strings.HasPrefix(arg, "--commands=") {
				return interactive
			}
			switch arg {
			case "--config", "--env-config", "--config-home", "--plugin-config", "--execute", "-e":
				skip = true
				continue
			}
		}
		if arg == "--rcfile" || arg == "--init-file" || arg == "--init-command" || arg == "-C" || arg == "-o" || arg == "-O" {
			skip = true
			continue
		}
		if arg == "--command" || strings.HasPrefix(arg, "--command=") {
			return interactive
		}
		if strings.HasPrefix(arg, "-") {
			if !strings.HasPrefix(arg, "--") {
				if strings.Contains(strings.TrimPrefix(arg, "-"), "i") {
					interactive = true
				}
				if strings.Contains(strings.TrimPrefix(arg, "-"), "c") {
					return interactive
				}
			}
			if arg == "--" {
				return interactive || index == len(args)-2 && !forceNoninteractive
			}
			continue
		}
		if strings.HasPrefix(arg, "+") {
			if strings.Contains(strings.TrimPrefix(arg, "+"), "i") {
				interactive = false
				forceNoninteractive = true
			}
			continue
		}
		return interactive
	}
	return interactive || !forceNoninteractive
}

func callerIdentity() (Identity, error) {
	pid, tty, _ := launcherShell()
	if pid == 0 {
		return identity(os.Getppid())
	}
	owner, err := identity(pid)
	if err == nil && owner.TTY != tty {
		return Identity{}, fmt.Errorf("launcher and its shell have different controlling terminals")
	}
	return owner, err
}

// Only skip one recognized development launcher. Never walk past sudo,
// scripts or other wrappers, or reinterpret a PID supplied to attachIdentity.
// Go's build is temporary. The project's make run target uses bin/lazyclash.
func launcherShell() (shellPID int, tty uint64, temporary bool) {
	pid := os.Getppid()
	base := "/proc/" + strconv.Itoa(pid)
	exe, err := os.Readlink(base + "/exe")
	name := filepath.Base(exe)
	if err != nil || name != "go" && name != "make" {
		return 0, 0, false
	}
	cmd, err := os.ReadFile(base + "/cmdline")
	if err != nil {
		return 0, 0, false
	}
	args := strings.Split(strings.TrimSuffix(string(cmd), "\x00"), "\x00")
	if name == "make" {
		dir, err := os.Readlink(base + "/cwd")
		self, exeErr := os.Executable()
		if err != nil || exeErr != nil || len(args) != 2 || args[1] != "run" || self != filepath.Join(dir, "bin", "lazyclash") {
			return 0, 0, false
		}
	} else if !goRunInvocation(args) {
		return 0, 0, false
	}
	info, err := os.Stat(base)
	if err != nil || !owned(info) {
		return 0, 0, false
	}
	proc, err := process.ReadStat(pid)
	if err != nil || proc.TTY == 0 || proc.ParentPID <= 1 {
		return 0, 0, false
	}
	return proc.ParentPID, uint64(proc.TTY), name == "go"
}

func goRunInvocation(args []string) bool {
	if len(args) < 3 || args[1] != "run" {
		return false
	}
	for _, arg := range args[2:] {
		switch arg {
		case "-race", "-trimpath", "-v", "-work":
			continue
		default:
			return arg == "." || arg == "./" || arg == "main.go" || arg == "./main.go"
		}
	}
	return false
}

func attachIdentity(shell string, pid int) (Identity, error) {
	wanted, err := identity(pid)
	if err != nil {
		return Identity{}, err
	}
	if wanted.Shell != shell {
		return Identity{}, fmt.Errorf("requested shell does not match running shell")
	}
	// A source command may use a command-substitution child. Only its actual
	// ancestor, on the same controlling terminal, may claim the pending request.
	ancestor := os.Getppid()
	for depth := 0; depth < 8 && ancestor > 1; depth++ {
		if ancestor == pid {
			return wanted, nil
		}
		proc, err := process.ReadStat(ancestor)
		if err != nil {
			break
		}
		ancestor = proc.ParentPID
	}
	return Identity{}, fmt.Errorf("shell is not an ancestor of this integration process")
}

func ownerAlive(owner Identity) bool {
	current, err := identity(owner.PID)
	return err == nil && current == owner
}

func owned(info os.FileInfo) bool {
	value, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(value.Uid) == os.Getuid()
}
