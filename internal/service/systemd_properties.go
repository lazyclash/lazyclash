package service

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"

	"github.com/nelvko/lazyclash/internal/dbusconn"
	"github.com/nelvko/lazyclash/internal/diag"
)

const (
	systemdService   = "org.freedesktop.systemd1"
	systemdPath      = "/org/freedesktop/systemd1"
	loginService     = "org.freedesktop.login1"
	propertiesGet    = "org.freedesktop.DBus.Properties.Get"
	propertiesGetAll = "org.freedesktop.DBus.Properties.GetAll"
)

// Preserve absence separately from a reported zero, notably for MainPID
// during removal. Never render the entire reply (it may contain secrets).
type systemdProperties map[string]string

func (s *Systemd) managerBus(ctx context.Context) (*dbus.Conn, error) {
	if s.Scope == System {
		return dbusconn.OpenSystem(ctx)
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if !filepath.IsAbs(dir) || os.Geteuid() == 0 {
		return nil, os.ErrNotExist
	}
	return dbusconn.OpenUser(ctx, filepath.Join(dir, "bus"))
}

// Use the local message bus, including its Hello handshake. A manager can
// run without a standard bus socket. Keep systemctl for that case only,
// never to override a rejected peer, malformed reply or interrupted query.
func (s *Systemd) show(ctx context.Context, unit, fields string) (systemdProperties, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.run == nil {
		bus, err := s.managerBus(ctx)
		if err == nil {
			defer bus.Close()
			return readSystemdProperties(ctx, bus, unit, fields)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, systemdBusError(ctx)
		}
	}
	args := []string{"--user", "show"}
	if unit != "" {
		args = append(args, unit)
	}
	out, err := s.command(ctx, "systemctl", append(args, "--property="+fields)...)
	if err != nil {
		return nil, err
	}
	return commandProperties(out)
}

func commandProperties(out []byte) (systemdProperties, error) {
	p := make(systemdProperties)
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if !ok {
			continue
		}
		// A later line must not mask an ownership change or a live PID.
		if _, duplicate := p[key]; duplicate {
			return nil, diag.New("diagnostic.service.duplicateProperty", "systemd returned a duplicate property")
		}
		p[key] = value
	}
	return p, nil
}

func systemdBusError(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return diag.New("diagnostic.service.bus", "cannot read systemd properties over D-Bus")
}

func readSystemdProperties(ctx context.Context, bus *dbus.Conn, unit, fields string) (systemdProperties, error) {
	if unit == "" {
		manager := bus.Object(systemdService, systemdPath)
		var reply dbus.Variant
		err := manager.CallWithContext(ctx, propertiesGet, 0, systemdService+".Manager", fields).Store(&reply)
		value, ok := reply.Value().(string)
		if err != nil || !ok || ctx.Err() != nil {
			return nil, systemdBusError(ctx)
		}
		return systemdProperties{fields: strings.TrimSpace(value)}, nil
	}

	// ValidName permits only ASCII letters, digits and '-' after "lazyclash-".
	// Addressing the unit object directly also returns LoadState for absent units.
	label := strings.ReplaceAll(strings.ReplaceAll(unit, "-", "_2d"), ".", "_2e")
	obj := bus.Object(systemdService, dbus.ObjectPath(systemdPath+"/unit/"+label))
	var reply map[string]dbus.Variant
	// An empty interface retrieves Unit and Service in one manager reply.
	err := obj.CallWithContext(ctx, propertiesGetAll, 0, "").Store(&reply)
	if err != nil {
		return nil, systemdBusError(ctx)
	}
	return unitProperties(ctx, reply, fields)
}

func unitProperties(ctx context.Context, reply map[string]dbus.Variant, fields string) (systemdProperties, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p := make(systemdProperties)
	for name := range strings.SplitSeq(fields, ",") {
		value, ok := unitProperty(name, reply[name].Value())
		if !ok {
			return nil, systemdBusError(ctx)
		}
		p[name] = value
	}
	return p, nil
}

// Normalize only the requested properties, without building key=value lines
// from paths or other variable data. Reject missing or mistyped attributes.
func unitProperty(name string, value any) (string, bool) {
	switch name {
	case "MainPID", "ExecMainPID", "NRestarts":
		n, ok := value.(uint32)
		return strconv.FormatUint(uint64(n), 10), ok
	case "ExecMainStatus":
		n, ok := value.(int32)
		return strconv.FormatInt(int64(n), 10), ok
	case "ExecMainStartTimestampMonotonic":
		n, ok := value.(uint64)
		return strconv.FormatUint(n, 10), ok
	case "InvocationID":
		id, ok := value.([]byte)
		if !ok || len(id) != 0 && len(id) != 16 {
			return "", false
		}
		return hex.EncodeToString(id), true
	case "NeedDaemonReload":
		reload, ok := value.(bool)
		if reload {
			return "yes", true
		}
		return "no", ok
	case "DropInPaths":
		paths, ok := value.([]string)
		if len(paths) > 0 {
			return "present", true
		}
		return "", ok
	default:
		text, ok := value.(string)
		return text, ok
	}
}

// logind's User.Linger property is authoritative even for accounts whose
// login name differs from their numeric UID. Never change it during a read.
func (s *Systemd) linger(ctx context.Context) (known, enabled bool) {
	if s.run == nil {
		bus, err := dbusconn.OpenSystem(ctx)
		if err == nil {
			defer bus.Close()
			return readLinger(ctx, bus)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, false
		}
	}
	out, err := s.command(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	if err != nil {
		return false, false
	}
	p, err := commandProperties(out)
	if err != nil {
		return false, false
	}
	switch strings.TrimSpace(p["Linger"]) {
	case "yes":
		return true, true
	case "no":
		return true, false
	default:
		return false, false
	}
}

func readLinger(ctx context.Context, bus *dbus.Conn) (known, enabled bool) {
	manager := bus.Object(loginService, "/org/freedesktop/login1")
	var path dbus.ObjectPath
	if err := manager.CallWithContext(ctx, loginService+".Manager.GetUser", 0, uint32(os.Getuid())).Store(&path); err != nil || !path.IsValid() {
		return false, false
	}
	var reply dbus.Variant
	if err := bus.Object(loginService, path).CallWithContext(ctx, propertiesGet, 0, loginService+".User", "Linger").Store(&reply); err != nil {
		return false, false
	}
	enabled, known = reply.Value().(bool)
	return known, enabled
}
