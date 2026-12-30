package sysproxy

import (
	"context"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/dbusconn"
)

// These messages are safe to surface in CLI/JSON and to translate in the UI.
// Never include the bus address or settings in a diagnostic.
type unavailable string

func (e unavailable) Error() string { return string(e) }

const (
	errLocal     unavailable = "run lazyclash in a local desktop terminal outside SSH, sudo, tmux or screen"
	errLogin     unavailable = "no active graphical login for this account. Open a terminal on the active local desktop"
	errAmbiguous unavailable = "desktop sessions disagree. Retry from the only active desktop for this account"
	errDisplay   unavailable = "no local Wayland or X11 display is reachable. Open a terminal on the desktop"
	errBus       unavailable = "cannot connect to the desktop session bus. Check the user D-Bus service or sign in again"
	errDesktop   unavailable = "unrecognized desktop proxy backend. Use a supported desktop or the terminal proxy"
	errACL       unavailable = "cannot safely preserve desktop access rules. Check file and directory ACLs or use the terminal proxy"
	errConfig    unavailable = "unsafe desktop configuration directory. Check HOME, XDG_CONFIG_HOME and whether only this account can write to it"
)

var desktopNames = map[string]string{
	"kde": "KDE Plasma", "gnome": "GNOME", "cinnamon": "Cinnamon", "mate": "MATE",
	"budgie": "Budgie", "unity": "Unity", "deepin": "Deepin", "pantheon": "Pantheon", "ukui": "UKUI",
}

type session struct {
	family, config, bus, loginID string
}

func (s session) journalDir() string { return filepath.Join(s.config, "lazyclash", "sysproxy") }

func detect(ctx context.Context) (session, error) {
	if err := ctx.Err(); err != nil {
		return session{}, err
	}
	uid := os.Getuid()
	if runtime.GOOS != "linux" {
		return session{}, errDesktop
	}
	if !localCaller(uid, os.Geteuid(), os.Getenv) {
		return session{}, errLocal
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = "/run/user/" + strconv.Itoa(uid)
	}
	wayland, x11 := os.Getenv("WAYLAND_DISPLAY"), os.Getenv("DISPLAY")
	if wayland == "" && x11 == "" {
		return session{}, errDisplay
	}
	l, err := callerLogin(ctx, uid)
	if err != nil {
		return session{}, err
	}
	// A Wayland login may use Xwayland. A stale WAYLAND_DISPLAY must
	// never stand in for the actual display of an X11 login.
	if l.kind == "x11" || os.Getenv("XDG_SESSION_TYPE") == "x11" {
		wayland = ""
	}
	if !displayAvailable(ctx, dir, wayland, x11) {
		return session{}, errDisplay
	}
	s := session{loginID: l.id, bus: sessionSocket(os.Getenv("DBUS_SESSION_BUS_ADDRESS"), dir, uid)}
	if s.bus == "" {
		return session{}, errBus
	}
	bus, err := dbusconn.OpenUser(ctx, s.bus)
	if err != nil {
		return session{}, errBus
	}
	defer bus.Close()
	names, err := busNames(ctx, bus, "ListNames")
	if err != nil {
		return session{}, errBus
	}
	s.family, err = selectDesktop(uid, os.Getenv, l, names, func(name string) (uint32, error) {
		var pid uint32
		err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, name).Store(&pid)
		return pid, err
	})
	if err != nil {
		return s, err
	}
	// Reuse the desktop's name list. Ordinary status checks should not
	// connect a second time or start an idle dconf service.
	if s.family != "kde" && !slices.Contains(names, dconfWriter) {
		activatable, err := busNames(ctx, bus, "ListActivatableNames")
		if err != nil || !slices.Contains(activatable, dconfWriter) {
			return s, errWriter
		}
	}
	account, err := user.LookupId(strconv.Itoa(uid))
	if err != nil || !filepath.IsAbs(account.HomeDir) || os.Getenv("HOME") != account.HomeDir {
		return s, errConfig
	}
	s.config = os.Getenv("XDG_CONFIG_HOME")
	if s.config == "" {
		s.config = filepath.Join(account.HomeDir, ".config")
	}
	s.config = strings.TrimSuffix(s.config, "/")
	if !filepath.IsAbs(s.config) || filepath.Clean(s.config) != s.config || !ownedPath(s.config, os.ModeDir, uid) {
		return s, errConfig
	}
	// store.Lock can create missing directories. Reject redirects and
	// foreign ownership at every existing journal directory first.
	for _, path := range []string{filepath.Dir(s.journalDir()), s.journalDir()} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			break
		}
		if err != nil || !owned(info, os.ModeDir, uid) {
			return s, errConfig
		}
	}
	return s, nil
}

func localCaller(uid, euid int, env func(string) string) bool {
	if uid != euid {
		return false
	}
	for _, key := range []string{"SSH_CLIENT", "SSH_CONNECTION", "SSH_TTY", "SUDO_USER", "SUDO_UID", "SUDO_GID", "SUDO_COMMAND", "PKEXEC_UID", "TMUX", "STY"} {
		if env(key) != "" {
			return false
		}
	}
	return true
}

func ownedPath(path string, kind os.FileMode, uid int) bool {
	info, err := os.Lstat(path)
	return err == nil && owned(info, kind, uid)
}

func owned(info os.FileInfo, kind os.FileMode, uid int) bool {
	if info.Mode().Type() != kind || kind == os.ModeDir && info.Mode().Perm()&0022 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == uid
}

// Both backends replace files via rename. Don't let directory write access
// silently override a read-only file or separate a user's hard links.
func writableConfig(path string, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || int(stat.Uid) != os.Getuid() || stat.Nlink != 1 ||
		info.Mode().Perm()&0200 == 0 || unix.Access(path, unix.W_OK) != nil {
		return false
	}
	if info.Mode().Perm()&0022 == 0 {
		return true
	}
	// With umask 0002 dconf-service writes a 0664 database inside its
	// private 0700 directory. No other account can reach the sole link.
	dir, err := os.Lstat(filepath.Dir(path))
	return err == nil && owned(dir, os.ModeDir, os.Getuid()) && dir.Mode().Perm() == 0700
}

// Replacing an ACL-bearing file using only its mode can grant access to
// the entire group. A new file may also inherit the directory's default ACL.
func hasACL(path, kind string) bool {
	if runtime.GOOS != "linux" {
		return false
	}
	_, err := unix.Getxattr(path, "system.posix_acl_"+kind, nil)
	return !errors.Is(err, unix.ENODATA) && !errors.Is(err, unix.ENOTSUP)
}

// Allow dbus-launch's local filesystem socket as well as the standard user
// bus. Do not parse or dial fallbacks, transports or executable addresses.
func sessionSocket(address, dir string, uid int) string {
	path := filepath.Join(dir, "bus")
	if address != "" {
		t, guid, hasGUID := strings.Cut(address, ",guid=")
		p, ok := strings.CutPrefix(t, "unix:path=")
		if !ok || strings.ContainsAny(p, ",;") {
			return ""
		}
		if hasGUID {
			if _, err := hex.DecodeString(guid); len(guid) != 32 || err != nil {
				return ""
			}
		}
		var err error
		if path, err = url.PathUnescape(p); err != nil {
			return ""
		}
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !ownedPath(path, os.ModeSocket, uid) {
		return ""
	}
	// A same-UID socket elsewhere (notably the system bus as root) is
	// insufficient evidence of a user bus.
	if filepath.Dir(path) == dir && ownedPath(dir, os.ModeDir, uid) ||
		filepath.Dir(path) == "/tmp" && strings.HasPrefix(filepath.Base(path), "dbus-") {
		return path
	}
	return ""
}

func displayAvailable(ctx context.Context, dir, wayland, x11 string) bool {
	dial := func(path string) bool {
		conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}
	if path := displaySocket(dir, wayland, ""); path != "" && ownedPath(path, os.ModeSocket, os.Getuid()) && dial(path) {
		return true
	}
	// A Wayland desktop can also provide a local Xwayland display. Linux
	// X servers may listen in the abstract namespace only.
	path := displaySocket(dir, "", x11)
	return path != "" && (dial(path) || dial("@"+path))
}

func displaySocket(dir, wayland, x11 string) string {
	if wayland != "" {
		if filepath.IsAbs(dir) && filepath.Clean(dir) == dir {
			if filepath.IsAbs(wayland) && filepath.Clean(wayland) == wayland && filepath.Dir(wayland) == dir {
				return wayland
			}
			if filepath.IsLocal(wayland) && filepath.Base(wayland) == wayland {
				return filepath.Join(dir, wayland)
			}
		}
		return ""
	}
	display, local := strings.CutPrefix(strings.TrimPrefix(x11, "unix"), ":")
	display, screen, hasScreen := strings.Cut(display, ".")
	if !local || display == "" || strings.Trim(display, "0123456789") != "" ||
		hasScreen && (screen == "" || strings.Trim(screen, "0123456789") != "") {
		return ""
	}
	return "/tmp/.X11-unix/X" + display
}

func selectDesktop(uid int, env func(string) string, l login, names []string, processID func(string) (uint32, error)) (string, error) {
	if l.id != "" {
		if id := env("XDG_SESSION_ID"); !l.local(uid) || id != "" && id != l.id {
			return "", errLogin
		}
		if t := env("XDG_SESSION_TYPE"); t != "" && t != "unspecified" && t != l.kind {
			return "", errLogin
		}
	}
	var shell string
	for name, family := range map[string]string{
		"org.kde.plasmashell": "kde", "org.gnome.Shell": "gnome", "org.Cinnamon": "cinnamon",
		"org.mate.Panel": "mate", "com.deepin.dde.Dock": "deepin", "org.deepin.dde.Dock1": "deepin",
	} {
		if slices.Contains(names, name) {
			if shell != "" && shell != family {
				return "", errAmbiguous
			}
			shell = family
		}
	}
	if l.id == "" && (uid == 0 || shell == "") {
		return "", errLogin
	}
	var family string
	for _, hint := range []string{env("XDG_CURRENT_DESKTOP"), l.desktop, env("XDG_SESSION_DESKTOP"), env("DESKTOP_SESSION")} {
		next := desktopFamily(hint)
		switch {
		case next == "":
			continue // An unknown session filename is not a conflicting desktop.
		case next == "-":
			return "", errDesktop
		case family == "":
			family = next
		// Without a shell name, allow compatible session hints for
		// the same backend. A shell alias requires an unambiguous
		// desktop before comparing the owners on the user bus.
		case next != family && (shell != "" || proxyBackend(next) != proxyBackend(family)):
			return "", errAmbiguous
		}
	}
	if family == "" {
		family = shell
	}
	if family == "" {
		return "", errDesktop
	}
	if shell != "" && shell != family {
		if shell != "gnome" {
			return "", errAmbiguous
		}
		if err := verifyShellAlias(family, names, processID); err != nil {
			return "", err
		}
	}
	return family, nil
}

func proxyBackend(desktop string) string {
	switch desktop {
	case "kde", "deepin":
		return desktop
	}
	return "gnome"
}

// Budgie WM, Compiz and Gala can also own org.gnome.Shell. Only verify
// this exception for an independently identified desktop. A launcher
// interface such as com.canonical.Unity can also belong to a GNOME dock.
func verifyShellAlias(family string, names []string, processID func(string) (uint32, error)) error {
	peer := map[string]string{
		"budgie":   "org.buddiesofbudgie.BudgieScreenshot",
		"unity":    "com.canonical.Unity",
		"pantheon": "io.elementary.gala",
	}[family]
	if peer == "" || !slices.Contains(names, peer) {
		return errAmbiguous
	}
	// A single process may use distinct D-Bus connections.
	owner, err := processID("org.gnome.Shell")
	if err != nil || owner == 0 {
		return errBus
	}
	pid, err := processID(peer)
	if err != nil || pid == 0 {
		return errBus
	}
	if pid != owner {
		return errAmbiguous
	}
	return nil
}

// XDG_CURRENT_DESKTOP is an ordered, colon-separated list. A desktop can
// advertise compatibility with GNOME without using its proxy settings.
func desktopFamily(value string) string {
	for token := range strings.SplitSeq(strings.ToLower(value), ":") {
		name := strings.TrimSpace(token)
		switch name {
		case "kde", "plasma", "plasmax11", "plasmawayland", "plasma-x11", "plasma-wayland":
			return "kde"
		case "x-cinnamon", "cinnamon", "cinnamon2d", "cinnamon-wayland":
			return "cinnamon"
		case "dde", "deepin":
			return "deepin"
		case "budgie-desktop", "budgie":
			return "budgie"
		case "unity7", "unity":
			return "unity"
		case "pantheon", "pantheon-wayland":
			return "pantheon"
		case "gnome", "mate", "ukui":
			return name
		case "xfce", "xfce4", "lxde", "lxqt", "cosmic":
			return "-"
		}
		if strings.HasPrefix(name, "gnome-") {
			return "gnome"
		}
	}
	return ""
}
