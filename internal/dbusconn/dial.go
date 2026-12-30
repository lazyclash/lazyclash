// Package dbusconn opens short-lived D-Bus connections on local Unix sockets.
// Callers select a trusted socket. Never autolaunch a bus, consult an ambient
// bus address or share a connection between sessions.
package dbusconn

import (
	"context"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/nelvko/lazyclash/internal/process"
)

// OpenSystem uses only the system bus at its fixed local address.
func OpenSystem(ctx context.Context) (*dbus.Conn, error) {
	return dial(ctx, "/run/dbus/system_bus_socket", nil)
}

// OpenUser verifies the user bus's kernel credentials before exchanging
// messages, even if the supplied runtime directory contains a symlink.
func OpenUser(ctx context.Context, socket string) (*dbus.Conn, error) {
	uid := os.Getuid()
	if uid != os.Geteuid() {
		return nil, os.ErrPermission
	}
	return dial(ctx, socket, &uid)
}

func dial(ctx context.Context, socket string, peerUID *int) (*dbus.Conn, error) {
	// Auth and Hello don't take contexts. Bound even a peer that accepts
	// connections but stops reading during authentication.
	deadline := time.Now().Add(3 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	raw, err := (&net.Dialer{Deadline: deadline}).DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, err
	}
	if peerUID != nil {
		_, uid := process.SocketPeer(raw.(*net.UnixConn))
		if uid < 0 || uid != *peerUID {
			raw.Close()
			return nil, os.ErrPermission
		}
	}
	if err := raw.SetDeadline(deadline); err != nil {
		raw.Close()
		return nil, err
	}
	conn, err := dbus.NewConn(raw, dbus.WithContext(ctx))
	if err != nil {
		raw.Close()
		return nil, err
	}
	if err = conn.Auth([]dbus.Auth{dbus.AuthExternal(strconv.Itoa(os.Getuid()))}); err == nil {
		err = conn.Hello()
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}
