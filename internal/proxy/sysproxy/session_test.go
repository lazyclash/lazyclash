package sysproxy

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/dbusconn"
)

func TestDesktopSelection(t *testing.T) {
	for _, tc := range []struct{ current, session, want string }{
		{"KDE", "plasmax11", "kde"},
		{"", "PlasmaWayland", "kde"},
		{"ubuntu:GNOME", "gnome-flashback-metacity", "gnome"},
		{"GNOME", "custom-session", "gnome"},
		{"X-Cinnamon", "cinnamon2d", "cinnamon"},
		{"MATE", "mate", "mate"},
		{"Budgie:GNOME", "gnome", "budgie"},
		{"Unity:Unity7:GNOME", "unity", "unity"},
		{"Pantheon", "pantheon", "pantheon"},
		{"", "pantheon-wayland", "pantheon"},
		{"UKUI", "ukui", "ukui"},
		{"DDE", "deepin", "deepin"},
		{"", "Deepin", "deepin"},
		{"XFCE:GNOME", "", ""},
		{"COSMIC:GNOME", "", ""},
		{"GNOME", "xfce", ""},
		{"GNOME", "plasma", ""},
		{"GNOME", "deepin", ""},
		{"", "", ""},
	} {
		l := login{id: "3", uid: 1000, kind: "wayland", class: "user", active: true, desktop: tc.session}
		env := func(key string) string {
			if key == "XDG_CURRENT_DESKTOP" {
				return tc.current
			}
			return ""
		}
		got, err := selectDesktop(1000, env, l, nil, unexpectedProcessLookup(t))
		if got != tc.want || (got == "") != (err != nil) {
			t.Errorf("current %q session %q: %q (%v), want %q", tc.current, tc.session, got, err, tc.want)
		}
	}
}

func TestLocalCallerAndLogin(t *testing.T) {
	for _, key := range []string{"SUDO_UID", "PKEXEC_UID", "SSH_CONNECTION", "TMUX", "STY"} {
		if localCaller(1000, 1000, func(k string) string { return map[string]string{key: "1"}[k] }) {
			t.Errorf("accepted %s", key)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*login)
	}{
		{"local X11", nil},
		{"remote", func(l *login) { l.remote = true }},
		{"inactive", func(l *login) { l.active = false }},
		{"foreign", func(l *login) { l.uid = 1000 }},
		{"greeter", func(l *login) { l.class = "greeter" }},
		{"stale", func(l *login) { l.id = "4" }},
		{"non-graphical", func(l *login) { l.kind = "tty" }},
		{"different display type", func(l *login) { l.kind = "wayland" }},
	} {
		l := login{id: "3", uid: 0, kind: "x11", class: "user", active: true, desktop: "kde"}
		if tc.change != nil {
			tc.change(&l)
		}
		env := func(k string) string { return map[string]string{"XDG_SESSION_ID": "3", "XDG_SESSION_TYPE": "x11"}[k] }
		if _, err := selectDesktop(0, env, l, nil, unexpectedProcessLookup(t)); (err != nil) != (tc.change != nil) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestUserManagerRequiresUniqueLocalLogin(t *testing.T) {
	active := login{id: "3", uid: 1000, kind: "wayland", class: "user", active: true, desktop: "kde"}
	remote, other, second := active, active, active
	remote.remote = true
	other.uid = 1001
	second.id = "4"
	if got, err := localLogin(1000, []login{other, active, remote}); err != nil || got != active {
		t.Fatalf("user service: %+v %v", got, err)
	}
	if _, err := localLogin(1000, []login{remote, other}); err != errLogin {
		t.Fatal(err)
	}
	if _, err := localLogin(1000, []login{active, second}); err != errAmbiguous {
		t.Fatal(err)
	}
}

func TestDesktopShellCompatibility(t *testing.T) {
	const uid = 1000
	for _, tc := range []struct {
		want, kind, desktop, current, service string
	}{
		{"budgie", "x11", "budgie-desktop", "Budgie:GNOME", "org.buddiesofbudgie.BudgieScreenshot"},
		{"unity", "x11", "unity", "Unity:Unity7:ubuntu", "com.canonical.Unity"},
		{"pantheon", "x11", "pantheon", "Pantheon", "io.elementary.gala"},
		{"pantheon", "wayland", "pantheon-wayland", "Pantheon", "io.elementary.gala"},
	} {
		t.Run(tc.desktop, func(t *testing.T) {
			l := login{id: "3", uid: uid, kind: tc.kind, class: "user", active: true, desktop: tc.desktop}
			env := map[string]string{"XDG_CURRENT_DESKTOP": tc.current, "DESKTOP_SESSION": tc.desktop,
				"XDG_SESSION_DESKTOP": tc.desktop, "XDG_SESSION_TYPE": tc.kind}
			if tc.kind == "wayland" {
				env["WAYLAND_DISPLAY"] = "wayland-0"
			} else {
				env["DISPLAY"] = ":1"
			}
			get := func(k string) string { return env[k] }
			names := []string{tc.service, "org.gnome.Shell"}
			pids := map[string]uint32{"org.gnome.Shell": 42, tc.service: 42}
			lookup := func(name string) (uint32, error) { return pids[name], nil }
			for _, session := range []login{l, {}} {
				if got, err := selectDesktop(uid, get, session, names, lookup); err != nil || got != tc.want {
					t.Errorf("login %q: got %q, %v", session.id, got, err)
				}
			}
			if _, err := selectDesktop(uid, get, l, []string{"org.gnome.Shell"}, unexpectedProcessLookup(t)); err != errAmbiguous {
				t.Errorf("unverified GNOME name: %v", err)
			}
			if _, err := selectDesktop(uid, get, l, append(names, "org.kde.plasmashell"), unexpectedProcessLookup(t)); err != errAmbiguous {
				t.Errorf("multiple desktop shells: %v", err)
			}
			pids[tc.service]++
			if _, err := selectDesktop(uid, get, l, names, lookup); err != errAmbiguous {
				t.Errorf("different owners: %v", err)
			}
			l.desktop = "gnome"
			if _, err := selectDesktop(uid, get, l, names, unexpectedProcessLookup(t)); err != errAmbiguous {
				t.Errorf("conflicting login: %v", err)
			}
		})
	}
}

func unexpectedProcessLookup(t *testing.T) func(string) (uint32, error) {
	return func(name string) (uint32, error) {
		t.Fatalf("unnecessary process lookup for %s", name)
		return 0, nil
	}
}

func TestShellAliasNeedsVerifiedOwners(t *testing.T) {
	names := []string{"org.gnome.Shell", "io.elementary.gala"}
	for _, missing := range names {
		for _, failure := range []error{nil, errors.New("name lost")} {
			err := verifyShellAlias("pantheon", names, func(name string) (uint32, error) {
				if name == missing {
					return 0, failure
				}
				return 42, nil
			})
			if err != errBus {
				t.Errorf("missing %s (lookup error %v): %v", missing, failure, err)
			}
		}
	}
}

func TestNoLoginManagerNeedsDesktopBusEvidence(t *testing.T) {
	env := func(key string) string { return map[string]string{"XDG_CURRENT_DESKTOP": "GNOME"}[key] }
	selectWithoutLogin := func(uid int, names ...string) (string, error) {
		return selectDesktop(uid, env, login{}, names, unexpectedProcessLookup(t))
	}
	if _, err := selectWithoutLogin(1000); err != errLogin {
		t.Fatal(err)
	}
	if got, err := selectWithoutLogin(1000, "org.gnome.Shell"); err != nil || got != "gnome" {
		t.Fatal(got, err)
	}
	// Ubuntu Dock advertises the Unity launcher API inside GNOME Shell.
	if got, err := selectWithoutLogin(1000, "org.gnome.Shell", "com.canonical.Unity"); err != nil || got != "gnome" {
		t.Fatal(got, err)
	}
	if _, err := selectWithoutLogin(1000, "com.canonical.Unity"); err != errLogin {
		t.Fatal(err)
	}
	if _, err := selectWithoutLogin(0, "org.gnome.Shell"); err != errLogin {
		t.Fatal(err)
	}
	if _, err := selectWithoutLogin(1000, "org.kde.plasmashell"); err != errAmbiguous {
		t.Fatal(err)
	}
	if _, err := selectWithoutLogin(1000, "org.kde.plasmashell", "org.gnome.Shell"); err != errAmbiguous {
		t.Fatal(err)
	}
	if localCaller(1000, 0, env) {
		t.Fatal("accepted uid change")
	}
}

func TestUserBusSocketAndTimeout(t *testing.T) {
	dir := privateDir(t)
	socket := filepath.Join(dir, "bus")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := "unix:path=" + socket
	for _, addr := range []string{"", address, address + ",guid=00112233445566778899aabbccddeeff"} {
		if got := sessionSocket(addr, dir, os.Getuid()); got != socket {
			t.Fatalf("bus %q: got %q", addr, got)
		}
	}
	for _, addr := range []string{"tcp:host=localhost", "unix:abstract=bus", "unixexec:path=/bin/true", address + ",guid=a", address + ";" + address, "unix:path=" + dir + "/x/../bus"} {
		if got := sessionSocket(addr, dir, os.Getuid()); got != "" {
			t.Fatalf("accepted %q", addr)
		}
	}
	if got := sessionSocket(address, dir, os.Getuid()+1); got != "" {
		t.Fatal("accepted foreign bus")
	}
	if got := sessionSocket(address, t.TempDir(), os.Getuid()); got != "" {
		t.Fatal("accepted a socket outside the runtime directory")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if bus, err := dbusconn.OpenUser(ctx, socket); err == nil {
		bus.Close()
		t.Fatal("accepted a hung bus")
	}
}

func TestInspectReportsReasonWithoutStartingABus(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "remote")
	s, err := Inspect(t.Context(), "owner")
	if err != nil || s.Mode != "" || s.Reason == "" {
		t.Fatalf("SSH: %+v %v", s, err)
	}
	if err := Set(t.Context(), "owner", 1234, ""); !errors.Is(err, errLocal) {
		t.Fatal(err)
	}
	if _, err := Reconcile(t.Context(), "owner", 0, ""); err != nil {
		t.Fatal(err)
	}
}

func TestDisplaySocketStaysLocal(t *testing.T) {
	for _, tc := range []struct{ wayland, display, want string }{
		{"wayland-1", "", "/run/user/501/wayland-1"},
		{"/run/user/501/wayland-1", "", "/run/user/501/wayland-1"},
		{"/run/user/0/wayland-0", "", ""},
		{"../wayland-0", "", ""},
		{"", ":91.0", "/tmp/.X11-unix/X91"},
		{"", "unix:0", "/tmp/.X11-unix/X0"},
		{"", ":1.x", ""},
		{"", ":91/../../other", ""},
		{"", "localhost:10.0", ""},
	} {
		if got := displaySocket("/run/user/501", tc.wayland, tc.display); got != tc.want {
			t.Errorf("displaySocket(%q, %q) = %q, want %q", tc.wayland, tc.display, got, tc.want)
		}
	}
}

// Run from the actual terminal, its sudo/login shell, and an SSH login of the
// same user. The check is read-only and never changes desktop settings.
func TestLiveDesktopSession(t *testing.T) {
	want := os.Getenv("LAZYCLASH_TEST_DESKTOP_SESSION")
	switch want {
	case "":
		t.Skip("set LAZYCLASH_TEST_DESKTOP_SESSION to a desktop family or none")
	case "none":
		want = ""
	case "gnome", "kde", "cinnamon", "mate", "budgie", "unity", "deepin", "pantheon", "ukui":
	default:
		t.Fatalf("invalid expected desktop %q", want)
	}
	session, err := detect(t.Context())
	if (want == "") != (err != nil) || want != "" && session.family != want {
		t.Fatalf("desktop = %q (%v), want %q", session.family, err, want)
	}
}
