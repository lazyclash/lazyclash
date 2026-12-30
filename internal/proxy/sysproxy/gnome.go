package sysproxy

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/nelvko/lazyclash/internal/dbusconn"
	"github.com/nelvko/lazyclash/internal/proxy"
)

const (
	dconfWriter             = "ca.desrt.dconf"
	errWriter   unavailable = "cannot verify the dconf writer. Check the desktop service and access to /proc or sign in again"
	errDDE      unavailable = "cannot confirm Deepin proxy settings. Check the DDE Network1 service"
)

var errDconfCommit = errors.New("could not apply the GSettings proxy transaction")

func (s session) dconf(ctx context.Context, c *change) (snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c == nil && s.family != "deepin" {
		return s.readDconf()
	}
	bus, err := dbusconn.OpenUser(ctx, s.bus)
	if err != nil {
		return nil, errBus
	}
	defer bus.Close()
	var blob []byte
	var writer dbus.BusObject
	if c != nil {
		blob, err = changeset(c)
		if err != nil {
			return nil, err
		}
		writer, err = s.checkedWriter(ctx, bus)
		if err != nil {
			return nil, err
		}
	}
	now, err := s.readDconf()
	if err != nil {
		return nil, err
	}
	if s.family == "deepin" && !matchesDDE(ctx, bus, now) {
		return nil, errDDE
	}
	if c == nil {
		return now, nil
	}
	// Change commits the entire group and notifies existing GSettings
	// clients. dconf has no compare-and-swap, so compare just before it.
	if !maps.Equal(now, c.Before) {
		return now, errChanged
	}
	if len(blob) == 0 {
		return nil, nil
	}
	var tag string
	err = writer.CallWithContext(ctx, dconfWriter+".Writer.Change", dbus.FlagNoAutoStart, blob).Store(&tag)
	if err != nil {
		return nil, errors.Join(errDconfCommit, ctx.Err())
	}
	return nil, nil
}

// Writer/user uses the service's own g_get_user_config_dir(). Pin the
// unique bus owner so a restart cannot redirect a checked write. The writer
// exposes no path query. Inspect only its own account's initial directory
// variables, never a shell or another session's process list.
func (s session) checkedWriter(ctx context.Context, bus *dbus.Conn) (dbus.BusObject, error) {
	call := func(method string, args ...any) *dbus.Call {
		return bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus."+method, 0, args...)
	}
	var name string
	var creds map[string]dbus.Variant
	if call("StartServiceByName", dconfWriter, uint32(0)).Err != nil ||
		call("GetNameOwner", dconfWriter).Store(&name) != nil || !strings.HasPrefix(name, ":") ||
		call("GetConnectionCredentials", name).Store(&creds) != nil {
		return nil, errWriter
	}
	pid, ok := creds["ProcessID"].Value().(uint32)
	if !ok || pid == 0 || creds["UnixUserID"].Value() != uint32(os.Getuid()) {
		return nil, errWriter
	}
	proc := filepath.Join("/proc", strconv.FormatUint(uint64(pid), 10))
	path := filepath.Join(proc, "environ")
	if !ownedPath(path, 0, os.Getuid()) {
		return nil, errWriter
	}
	env, err := os.ReadFile(path)
	if err != nil {
		return nil, errWriter
	}
	var home, config string
	for item := range bytes.SplitSeq(env, []byte{0}) {
		if v, ok := bytes.CutPrefix(item, []byte("XDG_CONFIG_HOME=")); ok {
			config = string(v)
		}
		if v, ok := bytes.CutPrefix(item, []byte("HOME=")); ok {
			home = string(v)
		}
	}
	clear(env)
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	if strings.TrimSuffix(config, "/") != s.config {
		return nil, errProfile
	}
	// A service can also have a different mount namespace.
	for _, part := range []string{"", "dconf", "dconf/user"} {
		local, localErr := os.Stat(filepath.Join(s.config, part))
		remote, remoteErr := os.Stat(filepath.Join(proc, "root", s.config, part))
		if part != "" && errors.Is(localErr, os.ErrNotExist) && errors.Is(remoteErr, os.ErrNotExist) {
			break
		}
		if localErr != nil || remoteErr != nil || !os.SameFile(local, remote) {
			return nil, errProfile
		}
	}
	return bus.Object(name, "/ca/desrt/dconf/Writer/user"), nil
}

// Older DDE installations can have the same schemas but a different
// control-panel backend. Confirm the current service's non-secret values.
func matchesDDE(ctx context.Context, bus *dbus.Conn, values snapshot) bool {
	const service = "org.deepin.dde.Network1"
	var owner string
	if bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, service).Store(&owner) != nil {
		return false
	}
	obj := bus.Object(owner, "/org/deepin/dde/Network1")
	call := func(method string, args ...any) *dbus.Call {
		return obj.CallWithContext(ctx, service+"."+method, dbus.FlagNoAutoStart, args...)
	}
	var mode, list string
	if call("GetProxyMethod").Store(&mode) != nil || values["mode"].Value != mode {
		return false
	}
	if call("GetProxyIgnoreHosts").Store(&list) != nil || list != values.ignoreHosts(", ") {
		return false
	}
	for _, scheme := range []string{"http", "https", "ftp", "socks"} {
		var host, port string
		if call("GetProxy", scheme).Store(&host, &port) != nil || values[scheme+"/host"].Value != host ||
			port != values[scheme+"/port"].Value {
			return false
		}
	}
	return true
}

func (s snapshot) ignoreHosts(separator string) string {
	return strings.ReplaceAll(strings.TrimSuffix(s["ignore-hosts"].Value, "\x00"), "\x00", separator)
}

func gsettingsTarget(original snapshot, ep endpoint) snapshot {
	list := ep.mergeHosts(original["ignore-hosts"].Value, "\x00")
	target := snapshot{"mode": {"manual", true}, "ignore-hosts": {list, true},
		"use-same-proxy": {"false", true}, "http/use-authentication": {"false", true}}
	port := strconv.Itoa(ep.Port)
	for _, scheme := range []string{"http", "https", "socks"} {
		target[scheme+"/host"] = field{proxy.Host, true}
		target[scheme+"/port"] = field{port, true}
	}
	// A native FTP proxy requests a protocol Mihomo doesn't serve.
	target["ftp/host"], target["ftp/port"] = field{"", true}, field{"0", true}
	return target
}
