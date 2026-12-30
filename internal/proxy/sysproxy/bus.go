package sysproxy

import (
	"context"
	"errors"
	"os"

	"github.com/godbus/dbus/v5"

	"github.com/nelvko/lazyclash/internal/dbusconn"
)

func busNames(ctx context.Context, conn *dbus.Conn, method string) ([]string, error) {
	var names []string
	err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus."+method, 0).Store(&names)
	return names, err
}

const loginService = "org.freedesktop.login1"

type login struct {
	id, kind, desktop, class string
	uid                      uint32
	active, remote           bool
}

func (l login) local(uid int) bool {
	return l.id != "" && int(l.uid) == uid && l.active && !l.remote &&
		(l.class == "user" || l.class == "user-early") && (l.kind == "x11" || l.kind == "wayland")
}

func readLogin(ctx context.Context, bus *dbus.Conn, path dbus.ObjectPath) (login, error) {
	var props map[string]dbus.Variant
	err := bus.Object(loginService, path).CallWithContext(ctx, "org.freedesktop.DBus.Properties.GetAll", 0, loginService+".Session").Store(&props)
	if err != nil {
		return login{}, errLogin
	}
	var user struct {
		UID  uint32
		Path dbus.ObjectPath
	}
	var l login
	if props["User"].Store(&user) != nil || props["Id"].Store(&l.id) != nil || l.id == "" ||
		props["Active"].Store(&l.active) != nil || props["Remote"].Store(&l.remote) != nil ||
		props["Class"].Store(&l.class) != nil || props["Type"].Store(&l.kind) != nil {
		return login{}, errLogin
	}
	l.uid = user.UID
	l.desktop, _ = props["Desktop"].Value().(string)
	return l, nil
}

// An empty result is reserved for systems without a login manager. A
// negative decision by logind must never fall back to environment hints.
func callerLogin(ctx context.Context, uid int) (login, error) {
	bus, err := dbusconn.OpenSystem(ctx)
	if errors.Is(err, os.ErrNotExist) {
		return login{}, nil
	}
	if err != nil {
		return login{}, errLogin
	}
	defer bus.Close()
	manager := bus.Object(loginService, "/org/freedesktop/login1")
	var path dbus.ObjectPath
	err = manager.CallWithContext(ctx, loginService+".Manager.GetSessionByPID", 0, uint32(os.Getpid())).Store(&path)
	if err == nil {
		return readLogin(ctx, bus, path)
	}
	var reply dbus.Error
	if !errors.As(err, &reply) {
		return login{}, errLogin
	}
	switch reply.Name {
	case "org.freedesktop.DBus.Error.ServiceUnknown":
		return login{}, nil
	case loginService + ".NoSessionForPID":
		// Konsole and GNOME Terminal can be launched by systemd --user,
		// outside any session scope. Only accept a single eligible login.
	default:
		return login{}, errLogin
	}
	if uid == 0 {
		return login{}, errLogin
	}
	var sessions []struct {
		ID         string
		UID        uint32
		Name, Seat string
		Path       dbus.ObjectPath
	}
	if err := manager.CallWithContext(ctx, loginService+".Manager.ListSessions", 0).Store(&sessions); err != nil {
		return login{}, errLogin
	}
	var candidates []login
	for _, row := range sessions {
		if int(row.UID) == uid {
			l, err := readLogin(ctx, bus, row.Path)
			if err != nil {
				return login{}, err
			}
			candidates = append(candidates, l)
		}
	}
	return localLogin(uid, candidates)
}

func localLogin(uid int, candidates []login) (login, error) {
	var found login
	for _, l := range candidates {
		if l.local(uid) {
			if found.id != "" {
				return login{}, errAmbiguous
			}
			found = l
		}
	}
	if found.id == "" {
		return login{}, errLogin
	}
	return found, nil
}
