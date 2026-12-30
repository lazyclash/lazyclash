package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/store"
)

const managedHeader = "# Managed by lazyclash.\n"

// Name excludes the .service suffix. UnitDir is the systemd user unit directory.
type Systemd struct {
	Name             string
	Scope            Scope
	Lifecycle        string
	Home             string
	UnitDir          string
	run              func(context.Context, string, ...string) ([]byte, error)
	installedContent string
	version          atomic.Int64
}

func NewSystemd(name string) (*Systemd, error) {
	if runtime.GOOS != "linux" {
		return nil, diag.New("diagnostic.service.platform", "core management requires Linux")
	}
	if !ValidName(name) {
		return nil, diag.New("diagnostic.service.name", "service name must match lazyclash-[A-Za-z0-9-]+")
	}
	if CurrentScope() == System {
		return &Systemd{Name: name, Scope: System, UnitDir: "/etc/systemd/system"}, nil
	}
	config := store.XDGBase(os.Getenv("XDG_CONFIG_HOME"), "")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, diag.New("diagnostic.service.userConfigDirectory", "find user config directory: %w", err)
		}
		config = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(config) {
		return nil, diag.New("diagnostic.service.configPath", "XDG_CONFIG_HOME must be an absolute path")
	}
	return &Systemd{Name: name, Scope: User, UnitDir: filepath.Join(config, "systemd", "user")}, nil
}

func (s *Systemd) command(ctx context.Context, command string, args ...string) ([]byte, error) {
	if command == "systemctl" && s.Scope == System && len(args) > 0 && args[0] == "--user" {
		args = args[1:]
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.run != nil {
		return s.run(ctx, command, args...)
	}
	// Never include arbitrary subprocess output in returned errors. A service's
	// output can contain subscription credentials or controller secrets.
	path := command
	if s.Scope == System {
		var err error
		path, err = syscmd.LookPath(command)
		if err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, path, args...)
	if s.Scope == System {
		cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "HOME=/", "LANG=C"}
	}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, diag.New("diagnostic.service.commandFailed", "%s failed: %w", command, err)
	}
	return out, nil
}

func (s *Systemd) unit() (string, error) {
	if !ValidName(s.Name) || !filepath.IsAbs(s.UnitDir) {
		return "", diag.New("diagnostic.service.invalidUnitDirectory", "invalid systemd service name or unit directory")
	}
	return s.Name + ".service", nil
}

func (s *Systemd) Check(ctx context.Context) error {
	if _, err := s.unit(); err != nil {
		return err
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", "--property=SystemState")
	if err == nil && systemdProperty(out, "SystemState") == "" {
		err = diag.New("diagnostic.service.managerState", "systemd did not return a nonempty SystemState property")
	}
	if err != nil {
		return s.managerError(err)
	}
	return nil
}

func (s *Systemd) managerError(err error) error {
	if s.Scope == System {
		return diag.New("diagnostic.service.systemManager", "systemd system manager is unavailable: %w", err)
	}
	return diag.New("diagnostic.service.manager", "systemd user manager is unavailable (check your user session and XDG_RUNTIME_DIR): %w", err)
}

// Ask the running manager, which may differ from the systemctl on disk.
// Cache only successful probes. Concurrent snapshot readers share this adapter.
func (s *Systemd) managerVersion(ctx context.Context) (int, error) {
	if v := s.version.Load(); v > 0 {
		return int(v), nil
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", "--property=Version")
	if err != nil {
		return 0, s.managerError(err)
	}
	value := systemdProperty(out, "Version")
	end := 0
	for end < len(value) && value[end] >= '0' && value[end] <= '9' {
		end++
	}
	v, err := strconv.Atoi(value[:end])
	if err != nil || v <= 0 {
		return 0, diag.New("diagnostic.service.managerVersion", "cannot determine the systemd manager version (systemctl show -p Version)")
	}
	s.version.Store(int64(v))
	return v, nil
}

// Read the named property rather than relying on --value, which older systemd
// tools do not support. Missing or empty values cannot confirm availability.
func systemdProperty(out []byte, name string) string {
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && key == name {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// CheckPersistent refuses to promise logout independence until logind confirms
// linger. Enabling linger is an explicit administrator/user action, never a
// hidden side effect of opening lazyclash or starting a proxy.
func (s *Systemd) CheckPersistent(ctx context.Context) error {
	if err := s.Check(ctx); err != nil {
		return err
	}
	if s.Scope == System {
		return nil
	}
	known, enabled := s.linger(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	if !known || !enabled {
		return diag.New("diagnostic.service.linger", "persistent user service requires linger; run loginctl enable-linger %d (administrator authorization may be required), then retry", os.Getuid())
	}
	return nil
}

// LingerAuthorization prepares an interactive loginctl command only for
// this account. A nil command means another session already enabled linger.
// SetAutostart still checks logind again before recording any new intent.
func (s *Systemd) LingerAuthorization(ctx context.Context) (*exec.Cmd, error) {
	if s.Scope != User || CurrentScope() != User || os.Getuid() != os.Geteuid() {
		return nil, errors.New("linger requires the current user")
	}
	status, err := s.Inspect(ctx)
	if err != nil {
		return nil, err
	}
	if status.EnableState != "disabled" || !status.LingerKnown {
		return nil, errors.New("cannot confirm service or linger state")
	}
	if status.Linger {
		return nil, nil
	}
	path, err := syscmd.LookPath("loginctl")
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, path, "enable-linger", strconv.Itoa(os.Getuid())), nil
}

func (s *Systemd) linger(ctx context.Context) (known, enabled bool) {
	out, err := s.command(ctx, "loginctl", "show-user", strconv.Itoa(os.Getuid()), "--property=Linger")
	if err != nil {
		return false, false
	}
	switch systemdProperty(out, "Linger") {
	case "yes":
		return true, true
	case "no":
		return true, false
	default:
		return false, false
	}
}

// Available rejects units in any user manager search directory, including
// vendor-supplied user units, and local dangling symlinks.
func (s *Systemd) Available(ctx context.Context) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(s.UnitDir, name)); err == nil {
		return diag.New("diagnostic.service.exists", "service %s already exists; refusing to overwrite it", name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return diag.New("diagnostic.service.inspectUnit", "inspect unit path: %w", err)
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property=LoadState")
	if err != nil {
		return diag.New("diagnostic.service.checkAvailability", "check service availability: %w", err)
	}
	if systemdProperty(out, "LoadState") != "not-found" {
		return diag.New("diagnostic.service.unknownAvailability", "service %s already exists or its availability is unknown", name)
	}
	return nil
}

func (s *Systemd) Inspect(ctx context.Context) (Status, error) {
	status, err := s.InspectProcess(ctx)
	if err != nil {
		return status, err
	}
	return s.withLinger(ctx, status)
}

func (s *Systemd) withLinger(ctx context.Context, status Status) (Status, error) {
	// Linger applies only to a user manager.
	if s.Scope != System {
		status.LingerKnown, status.Linger = s.linger(ctx)
	}
	return status, ctx.Err()
}

// InspectProcess observes the unit and its current main process in one
// systemctl query. Inspect also reads the user manager's linger state.
func (s *Systemd) InspectProcess(ctx context.Context) (Status, error) {
	status, _, err := s.showProcess(ctx, false)
	return status, err
}

func (s *Systemd) showProcess(ctx context.Context, ownership bool) (Status, []byte, error) {
	name, err := s.unit()
	if err != nil {
		return Status{}, nil, err
	}
	version, err := s.managerVersion(ctx)
	if err != nil {
		return Status{}, nil, err
	}
	// systemctl 219 exits with status 1 for an unknown property, even if
	// it successfully returned every other property in the request.
	properties := "--property=LoadState,ActiveState,SubState,MainPID,ExecMainPID,ExecMainStartTimestampMonotonic,Result,ExecMainStatus"
	if version >= 232 {
		properties += ",InvocationID"
	}
	if version >= 235 {
		properties += ",NRestarts"
	}
	properties += ",UnitFileState"
	if ownership {
		properties += "," + unitOwnershipFields
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", name, properties)
	if err != nil {
		return Status{}, nil, diag.New("diagnostic.service.inspect", "cannot query %s on systemd %d: %w", name, version, err)
	}
	status, err := s.parseProcess(ctx, name, version, out)
	return status, out, err
}

func (s *Systemd) parseProcess(ctx context.Context, name string, version int, out []byte) (Status, error) {
	status := Status{Scope: s.ServiceScope(), State: "unknown"}
	load := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "LoadState":
			load = value
		case "ActiveState":
			status.State = value
		case "SubState":
			status.SubState = value
		case "Result":
			status.Result = value
		case "InvocationID":
			status.Invocation = value
		case "ExecMainStatus":
			exit, err := strconv.Atoi(value)
			if err != nil || exit < 0 {
				return Status{}, diag.New("diagnostic.service.invalidExit", "systemd returned an invalid exit status")
			}
			status.ExitCode = exit
		case "NRestarts":
			restarts, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return Status{}, diag.New("diagnostic.service.invalidRestarts", "systemd returned an invalid restart count")
			}
			status.Restarts = restarts
		case "UnitFileState":
			status.EnableState = value
			status.Enabled = value == "enabled"
		case "MainPID":
			pid, err := strconv.Atoi(value)
			if err != nil || pid < 0 {
				return Status{}, diag.New("diagnostic.service.invalidPID", "systemd returned an invalid process ID")
			}
			status.PID = pid
		}
	}
	switch load {
	case "error", "bad-setting":
		return Status{}, unitLoadError(name, version)
	case "masked":
		return Status{}, diag.New("diagnostic.service.masked", "systemd has masked %s; check why it was masked before starting it", name)
	case "not-found":
		status.State = "not-found"
	}
	status.Active = status.State == "active"
	// The user bus can reach a service outside the caller's network
	// namespace. Reject that observation before a configuration transaction
	// treats an active listener in another namespace as a dormant policy.
	if status.Active && s.Home != "" {
		record, _ := ReadInstance(filepath.Join(s.Home, "installation"))
		if record.Network {
			if err := tun.VerifyNamespace(status.PID); err != nil {
				return Status{}, err
			}
		}
	}
	// ExecMain* can describe the last run even after exit. Only associate its
	// timestamp with an active, matching current MainPID.
	mainPID, _ := strconv.Atoi(systemdProperty(out, "ExecMainPID"))
	start, _ := strconv.ParseUint(systemdProperty(out, "ExecMainStartTimestampMonotonic"), 10, 64)
	if status.Active && status.PID > 0 && mainPID == status.PID && start > 0 {
		now, monotonic, err := processClock()
		if err == nil {
			status.StartedAt = processStartedAt(start, now, monotonic)
			if !status.StartedAt.IsZero() {
				status.StartTimestampMonotonic = start
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	return status, nil
}

func unitLoadError(name string, version int) error {
	return diag.New("diagnostic.service.unitLoad", "systemd %d cannot load %s; check its syntax with systemd-analyze verify", version, name)
}

// quoteArg follows systemd.syntax(7), not shell quoting. Specifier expansion
// also happens inside quotes, so literal percent signs must be doubled.
func quoteArg(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\n\r") {
		return "", diag.New("diagnostic.service.absolutePaths", "service paths must be absolute and contain no NUL or newline")
	}
	path = strings.ReplaceAll(path, "\\", "\\\\")
	path = strings.ReplaceAll(path, `"`, `\"`)
	path = strings.ReplaceAll(path, "%", "%%")
	return `"` + path + `"`, nil
}

func (s *Systemd) ServiceScope() Scope {
	if s.Scope == System {
		return System
	}
	return User
}

func (s *Systemd) BackendName() string { return SystemdBackend }

func (s *Systemd) Account() string { return serviceAccount(s.Name) }

func (s *Systemd) Identity() (int, int, error) { return ServiceIdentity(s.Name) }

func (s *Systemd) PrepareIdentity(ctx context.Context) error {
	if s.Scope != System {
		return nil
	}
	return PrepareServiceIdentity(ctx, s.Name)
}

func (s *Systemd) content(ctx context.Context, bin, config, data string) (string, error) {
	var record InstanceRecord
	if s.Home != "" {
		record, _ = ReadInstance(filepath.Join(s.Home, "installation"))
	}
	return s.definition(ctx, bin, config, data, record.Network)
}

func (s *Systemd) definition(ctx context.Context, bin, config, data string, network bool) (string, error) {
	return s.renderDefinition(ctx, bin, config, data, network, false)
}

func (s *Systemd) renderDefinition(ctx context.Context, bin, config, data string, network, previous bool) (string, error) {
	version, err := s.managerVersion(ctx)
	if err != nil {
		return "", err
	}
	// Type=exec arrived in 240. On older managers use the 219 syntax for
	// the entire unit, including start limits and privileged lifecycle hooks.
	legacy := version < 240
	quote := func(path string) (string, error) {
		// 219 has no ':' prefix to disable environment expansion. Never
		// allow a literal path to turn into a different command at launch.
		if legacy && strings.Contains(path, "$") {
			return "", diag.New("diagnostic.service.dollarPath", "systemd %d requires service paths without a dollar sign ($)", version)
		}
		return quoteArg(path)
	}
	scope := s.ServiceScope()
	if scope == User && s.Lifecycle != "" {
		// The user launcher derives these paths from Home. Reject any other
		// layout at registration and verification, even for a stopped unit.
		base := filepath.Join(s.Home, "installation")
		if bin != BinaryPath(base, network) || config != filepath.Join(base, "current", "config.yaml") || data != filepath.Join(base, "runtime") {
			return "", errors.New("user core paths do not match the installation")
		}
	}
	if network {
		if s.Home == "" || s.Lifecycle == "" {
			return "", errors.New("network authorization requires verified service lifecycle hooks")
		}
		if s.ServiceScope() == System && version < 229 {
			return "", errors.New("this systemd does not support ambient CAP_NET_ADMIN")
		}
		config = BootPath(filepath.Join(s.Home, "installation"))
	}
	paths := []string{bin, config, data}
	for i := range paths {
		paths[i], err = quote(paths[i])
		if err != nil {
			return "", err
		}
	}
	content := managedHeader + "[Unit]\nDescription=lazyclash Mihomo " + string(scope) + " service\nAfter=network.target\n"
	prefix := ":"
	if legacy {
		content += "\n[Service]\nType=simple\nStartLimitInterval=60s\nStartLimitBurst=5\n"
		prefix = ""
	} else {
		content += "StartLimitIntervalSec=60s\nStartLimitBurst=5\n\n[Service]\nType=exec\n"
	}
	command := paths[0] + " -d " + paths[2] + " -f " + paths[1]
	var hookCommand func(string) string
	if s.Lifecycle != "" {
		lifecycle, err := quote(s.Lifecycle)
		if err != nil {
			return "", err
		}
		home, err := quote(s.Home)
		if err != nil {
			return "", err
		}
		hookCommand = func(action string) string {
			return lifecycle + " __service " + action + " --home " + home + " --service-name " + s.Name
		}
		if scope == User && !previous {
			// systemd --user can pass inheritable capabilities to every
			// service. Drop them in the main process before execing Mihomo.
			command = hookCommand("exec-core")
		}
	}
	content += "ExecStart=" + prefix + command + "\nRestart=on-failure\nRestartSec=2s\nTimeoutStopSec=15s\nKillMode=control-group\nStandardOutput=null\nStandardError=null\nUMask=0077\n"
	if network && scope == User {
		content += "NoNewPrivileges=false\n"
	} else {
		content += "NoNewPrivileges=true\n"
	}
	// Mihomo's launch environment can otherwise override the generated YAML,
	// including redirecting the authentication-free Unix listener.
	content += "Environment=CLASH_CONFIG_STRING= CLASH_OVERRIDE_EXTERNAL_UI_DIR= CLASH_OVERRIDE_EXTERNAL_CONTROLLER= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_TLS= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_UNIX= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_PIPE= CLASH_OVERRIDE_EXTERNAL_CONTROLLER_ROUTING_MARK= CLASH_OVERRIDE_SECRET=\n"
	target := "default.target"
	if scope == System {
		target = "multi-user.target"
		content += "User=" + s.Account() + "\nGroup=" + s.Account() + "\n"
		// Only the fixed hooks run as root. The core always runs under the
		// dedicated account with a read-only system.
		if legacy {
			writable := paths[2]
			if network && version < 233 {
				// On systemd 229–232 PermissionsStartOnly skips the UID
				// change for hooks, but not the read-only mount namespace.
				// The root hooks atomically publish boot.yaml and status
				// under Home and coordinate only in the UID 0 slot. DAC
				// still limits the dedicated core account to runtime.
				if filepath.Clean(s.Home) == "/" || filepath.Clean(data) != filepath.Join(s.Home, "installation", "runtime") {
					return "", errors.New("invalid system service runtime directory")
				}
				home, err := quote(s.Home)
				if err != nil {
					return "", err
				}
				writable = home + ` "` + tun.SystemOwnerDirectory + `"`
			}
			content += "PermissionsStartOnly=true\nReadOnlyDirectories=/\nProtectHome=true\nPrivateTmp=true\nReadWriteDirectories=" + writable + "\n"
		} else {
			content += "ProtectSystem=strict\nProtectHome=true\nPrivateTmp=true\nReadWritePaths=" + paths[2] + "\n"
			prefix = "+:"
		}
		if network {
			content += "CapabilityBoundingSet=CAP_NET_ADMIN\nAmbientCapabilities=CAP_NET_ADMIN\n"
		} else {
			content += "CapabilityBoundingSet=\n"
			if !legacy {
				content += "AmbientCapabilities=\n"
			}
		}
	}
	if hookCommand != nil {
		for _, hook := range [][2]string{{"ExecStartPre", "prepare"}, {"ExecStartPost", "ready"}, {"ExecStopPost", "cleanup"}} {
			content += hook[0] + "=" + prefix + hookCommand(hook[1]) + "\n"
		}
	}
	return content + "\n[Install]\nWantedBy=" + target + "\n", nil
}

// Install publishes a complete unit atomically without replacing any file.
// It deliberately does not enable or start the service.
func (s *Systemd) Install(ctx context.Context, bin, config, data string) error {
	if err := s.Available(ctx); err != nil {
		return err
	}
	content, err := s.content(ctx, bin, config, data)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.UnitDir, 0700); err != nil {
		return diag.New("diagnostic.service.createDirectory", "create user unit directory: %w", err)
	}
	tmp, err := os.CreateTemp(s.UnitDir, ".lazyclash-unit-*")
	if err != nil {
		return diag.New("diagnostic.service.stageUnit", "stage service unit: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(content)
	if writeErr == nil {
		writeErr = tmp.Sync()
	}
	staged, statErr := tmp.Stat()
	closeErr := tmp.Close()
	if err := errors.Join(writeErr, statErr, closeErr); err != nil {
		return diag.New("diagnostic.service.writeUnit", "write service unit: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(s.UnitDir, s.Name+".service")
	if err := os.Link(tmp.Name(), path); err != nil {
		return diag.New("diagnostic.service.publishUnit", "publish service unit without overwriting: %w", err)
	}
	s.installedContent = content
	if err := s.reloadInstalled(ctx); err != nil {
		// A replacement during reload is not ours, even if its text matches.
		current, removeErr := os.Lstat(path)
		if removeErr == nil && !os.SameFile(staged, current) {
			removeErr = diag.New("diagnostic.service.modifiedUnit", "service unit differs from this installation; refusing to modify it")
		}
		if removeErr == nil {
			removeErr = verifyFile(path, content)
		}
		if removeErr == nil {
			removeErr = os.Remove(path)
		}
		if removeErr == nil {
			s.installedContent = ""
		}
		// A reload can fail after the manager read the unit. Invalidate that
		// cache using a fresh context even when the caller cancelled.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, reloadErr := s.command(cleanupCtx, "systemctl", "--user", "daemon-reload")
		return errors.Join(err, removeErr, reloadErr)
	}
	return nil
}

// A successful daemon-reload does not mean this unit parsed.
func (s *Systemd) reloadInstalled(ctx context.Context) error {
	if _, err := s.command(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return diag.New("diagnostic.service.reloadDefinitions", "reload service definitions: %w", err)
	}
	name := s.Name + ".service"
	version := int(s.version.Load())
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property=LoadState")
	if err != nil {
		return diag.New("diagnostic.service.inspect", "cannot query %s on systemd %d: %w", name, version, err)
	}
	if systemdProperty(out, "LoadState") != "loaded" {
		return unitLoadError(name, version)
	}
	return nil
}

const unitOwnershipFields = "FragmentPath,DropInPaths,NeedDaemonReload"

// InspectOwned also reports the user manager's linger policy.
func (s *Systemd) InspectOwned(ctx context.Context, bin, config, data string) (Status, error) {
	return s.inspectOwned(ctx, bin, config, data, true)
}

// InspectOwnedProcess checks ownership and process state in one manager
// reply, without querying autostart policy. The result is a point-in-time observation.
func (s *Systemd) InspectOwnedProcess(ctx context.Context, bin, config, data string) (Status, error) {
	return s.inspectOwned(ctx, bin, config, data, false)
}

func (s *Systemd) inspectOwned(ctx context.Context, bin, config, data string, linger bool) (Status, error) {
	_, path, err := s.verifyDefinition(ctx, bin, config, data)
	if err != nil {
		return Status{}, err
	}
	status, out, err := s.showProcess(ctx, true)
	if err != nil {
		return Status{}, err
	}
	if err := verifyLoadedDefinition(out, path); err != nil {
		return Status{}, err
	}
	if linger {
		status, err = s.withLinger(ctx, status)
		if err != nil {
			return Status{}, err
		}
	}
	// The unit on disk may have changed while either command ran.
	if _, _, err := s.verifyDefinition(ctx, bin, config, data); err != nil {
		return Status{}, err
	}
	return status, nil
}

// Verify checks that this installation owns the exact unit definition currently
// known to the manager. Drop-ins are rejected because they can change ExecStart.
func (s *Systemd) Verify(ctx context.Context, bin, config, data string) error {
	name, path, err := s.verifyDefinition(ctx, bin, config, data)
	if err != nil {
		return err
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property="+unitOwnershipFields)
	if err != nil {
		return diag.New("diagnostic.service.verifyLoaded", "verify loaded service ownership: %w", err)
	}
	return verifyLoadedDefinition(out, path)
}

func (s *Systemd) verifyDefinition(ctx context.Context, bin, config, data string) (name, path string, err error) {
	name, err = s.unit()
	if err != nil {
		return "", "", err
	}
	expected, err := s.content(ctx, bin, config, data)
	if err != nil {
		return "", "", err
	}
	path = filepath.Join(s.UnitDir, name)
	return name, path, verifyFile(path, expected)
}

func verifyLoadedDefinition(out []byte, path string) error {
	return verifyUnitOwner(out, path, false)
}

func verifyUnitOwner(out []byte, path string, allowPendingReload bool) error {
	fragment := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "FragmentPath":
			fragment = value
		case "NeedDaemonReload":
			if value == "yes" && !allowPendingReload {
				return diag.New("diagnostic.service.changedDefinition", "service definition changed without daemon-reload; refusing to control an unverified loaded unit")
			}
		case "DropInPaths":
			if value != "" {
				return diag.New("diagnostic.service.dropins", "service has additional drop-ins; refusing to control a modified unit")
			}
		}
	}
	if fragment != path {
		return diag.New("diagnostic.service.foreignLoaded", "loaded service belongs to a different installation or is not loaded")
	}
	return nil
}

func verifyFile(path, expected string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return diag.New("diagnostic.service.inspectOwnership", "inspect service ownership: %w", err)
	}
	if !info.Mode().IsRegular() {
		return diag.New("diagnostic.service.regularUnit", "refusing to modify a service unit that is not a regular file")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return diag.New("diagnostic.service.readOwnership", "read service ownership: %w", err)
	}
	if string(content) != expected {
		return diag.New("diagnostic.service.modifiedUnit", "service unit differs from this installation; refusing to modify it")
	}
	return nil
}

// RemoveOwned removes only this installation's unit. It is safe to call after
// an unsuccessful Install which left no unit. No process is stopped.
func (s *Systemd) RemoveOwned(ctx context.Context, bin, config, data string) error {
	registration, err := s.Registration()
	if err != nil || registration.Identity == "" {
		return err
	}
	return s.RemoveRegistered(ctx, bin, config, data, registration)
}

// RemoveRegistered keeps the uninstall transaction's original identity across
// manager queries, even if a new unit with the same contents appears.
func (s *Systemd) RemoveRegistered(ctx context.Context, bin, config, data string, registration Registration) error {
	if err := s.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	expected, err := s.content(ctx, bin, config, data)
	if err != nil {
		return err
	}
	return s.remove(ctx, expected, registration)
}

// Remove rolls back only a unit created by Install on this Systemd instance.
// Use RemoveOwned when the installation was created by an earlier process.
func (s *Systemd) Remove(ctx context.Context) error {
	if s.installedContent == "" {
		return diag.New("diagnostic.service.noInstalledUnit", "no service unit was installed by this operation")
	}
	registration, err := s.Registration()
	if err != nil || registration.Identity == "" {
		return err
	}
	return s.remove(ctx, s.installedContent, registration)
}

func (s *Systemd) remove(ctx context.Context, expected string, registration Registration) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	path := filepath.Join(s.UnitDir, name)
	check := func() error {
		if err := s.checkStoppedForRemoval(ctx, name, "loaded"); err != nil {
			return err
		}
		if err := verifyFile(path, expected); err != nil {
			return err
		}
		return registration.check(s.Registration())
	}
	if err := check(); err != nil {
		return err
	}
	// Remove activation links before deleting the owned definition. Leaving a
	// dangling wants/ link could silently enable a later installation of the
	// same name. disable never stops or starts the already verified service.
	if _, err := s.command(ctx, "systemctl", "--user", "disable", name); err != nil {
		return diag.New("diagnostic.service.disableRemoval", "disable activation before removing service: %w", err)
	}
	// A manual start or replacement during disable must preserve the unit.
	if err := check(); err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return diag.New("diagnostic.service.removeUnit", "remove service unit: %w", err)
	}
	s.installedContent = ""
	return s.ReloadRemoved(ctx)
}

func (s *Systemd) Action(ctx context.Context, action string) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	switch action {
	case "start", "stop", "restart", "try-restart":
	default:
		return diag.New("diagnostic.service.action", "service action must be start, stop, or restart")
	}
	if _, err := s.command(ctx, "systemctl", "--user", action, name); err != nil {
		return diag.New("diagnostic.service.control", "%s service %s: %w", action, name, err)
	}
	if action == "stop" {
		waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		for {
			status, err := s.InspectProcess(waitCtx)
			if err != nil {
				return diag.New("diagnostic.service.confirmStop", "confirm service stop: %w", err)
			}
			if status.PID == 0 && (status.State == "inactive" || status.State == "failed" || status.State == "not-found") {
				return nil
			}
			select {
			case <-waitCtx.Done():
				return diag.New("diagnostic.service.notStopped", "service did not stop: %w", waitCtx.Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return nil
}

// ResetFailedOwned clears the start limit and restart counter on this unit only.
// It is used during rollback and for explicit starts after ownership checks.
func (s *Systemd) ResetFailedOwned(ctx context.Context, bin, config, data string) error {
	if err := s.Verify(ctx, bin, config, data); err != nil {
		return err
	}
	name, err := s.unit()
	if err != nil {
		return err
	}
	if _, err := s.command(ctx, "systemctl", "--user", "reset-failed", name); err != nil {
		return diag.New("diagnostic.service.resetFailed", "reset systemd service failure and start counters: %w", err)
	}
	return nil
}

// SetEnabled changes only boot/login activation; it never starts or stops the
// process. The application verifies installation ownership before calling it.
func (s *Systemd) SetEnabled(ctx context.Context, enabled bool) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	action := "disable"
	if enabled {
		if err := s.CheckPersistent(ctx); err != nil {
			return err
		}
		action = "enable"
	}
	if _, err := s.command(ctx, "systemctl", "--user", action, name); err != nil {
		return diag.New("diagnostic.service.activation", "%s service activation: %w", action, err)
	}
	status, err := s.InspectProcess(ctx)
	if err != nil {
		return err
	}
	// A separate runtime-only wants link can survive a persistent disable.
	if !enabled && status.EnableState == "enabled-runtime" {
		if _, err := s.command(ctx, "systemctl", "--user", "--runtime", "disable", name); err != nil {
			return diag.New("diagnostic.service.activation", "%s service activation: %w", action, err)
		}
		status, err = s.InspectProcess(ctx)
		if err != nil {
			return err
		}
	}
	if status.Enabled != enabled || status.EnableState == "" || status.EnableState == "enabled-runtime" {
		return diag.New("diagnostic.service.enableConfirm", "systemd did not confirm the requested service activation setting")
	}
	return nil
}

// SetNetwork switches between the two exact definitions of the same unit.
// Replacing its file leaves the service manager and enablement links intact.
// It is idempotent so an interrupted authorization can be rolled back safely.
func (s *Systemd) SetNetwork(ctx context.Context, network bool) error {
	name, err := s.unit()
	if err != nil {
		return err
	}
	path := filepath.Join(s.UnitDir, name)
	base := filepath.Join(s.Home, "installation")
	definition := func(enabled bool) (string, error) {
		return s.definition(ctx, BinaryPath(base, enabled), filepath.Join(base, "current", "config.yaml"), filepath.Join(base, "runtime"), enabled)
	}
	next, err := definition(network)
	if err != nil {
		return err
	}
	if err := verifyFile(path, next); err != nil {
		old, err := definition(!network)
		if err != nil {
			return err
		}
		if err := s.replaceDefinition(path, old, next); err != nil {
			return err
		}
	}
	return s.loadDefinition(ctx, name, path, next)
}

func (s *Systemd) replaceDefinition(path, old, next string) error {
	if err := verifyFile(path, old); err != nil {
		return err
	}
	return store.Replace(path, []byte(next), []byte(old), 0600)
}

func (s *Systemd) loadDefinition(ctx context.Context, name, path, next string) error {
	s.installedContent = next
	if err := s.reloadInstalled(ctx); err != nil {
		return err
	}
	if err := verifyFile(path, next); err != nil {
		return err
	}
	out, err := s.command(ctx, "systemctl", "--user", "show", name, "--property="+unitOwnershipFields)
	if err != nil {
		return err
	}
	return verifyLoadedDefinition(out, path)
}
