// Package shellproxy coordinates a calling shell's proxy request with its
// in-process prompt hook. It never changes the environment of a parent process.
package shellproxy

import "time"

const SessionVariable = "LAZYCLASH_SHELL_SESSION"

type Manager struct {
	HomeDir      string
	ConfigDir    string
	StateDir     string
	caller       func() (Identity, error)
	attachCaller func(string, int) (Identity, error)
	liveness     func(Identity) ownerState
}

type Endpoint struct {
	Bypass     string `json:"bypass,omitempty"`
	Namespace  string `json:"namespace"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	AuthHash   string `json:"auth_hash,omitempty"`
	AuthConfig string `json:"auth_config,omitempty"`
}

type Status struct {
	Shell string `json:"shell"`
	// Startup files and the live prompt hook have independent lifetimes.
	// An empty value means this session cannot manage startup files.
	Integration       string `json:"-"`
	CanStartBash      bool   `json:"can_start_bash,omitempty"`
	SessionID         string `json:"session_id,omitempty"`
	State             string `json:"state"`
	Installed         bool   `json:"installed"`
	Loaded            bool   `json:"loaded"`
	HookConfirmed     bool   `json:"hook_confirmed"`
	Managed           bool   `json:"managed,omitempty"`
	External          bool   `json:"external,omitempty"`
	Desired           bool   `json:"desired"`
	Applied           bool   `json:"applied"`
	Pending           bool   `json:"pending"`
	LoadCommand       string `json:"-"`
	ActivationCommand string `json:"activation_command,omitempty"`
	Detail            string `json:"detail,omitempty"`
	Diagnostic        error  `json:"-"`
	Revision          uint64 `json:"revision"`
	MixedPort         int    `json:"mixed_port,omitempty"`
	// The shell still needs to acknowledge a newer revision, but its
	// confirmed state already matches the request (for example after Undo).
	RevisionOnly bool `json:"-"`
}

// ShowExternal distinguishes an inherited address from a pending operation
// or an integration error that needs the user's attention first.
func (s Status) ShowExternal() bool {
	return s.External && (s.State == "off" || s.State == "uninstalled" || s.State == "unsupported" || s.RevisionOnly && !s.Desired)
}

type Attachment struct {
	SessionID    string
	SessionDir   string
	EndpointFile string
}

type ownerState uint8

const (
	ownerUnknown ownerState = iota
	ownerLive
	ownerGone
)

type Identity struct {
	UID          int    `json:"uid"`
	PID          int    `json:"pid"`
	Start        string `json:"start"`
	BootID       string `json:"boot_id"`
	TTY          uint64 `json:"tty"`
	Shell        string `json:"shell"`
	PIDNamespace string `json:"pid_namespace"`
}

type ownerRecord struct {
	SessionID string    `json:"session_id"`
	Owner     Identity  `json:"owner"`
	Temporary bool      `json:"temporary,omitempty"`
	Namespace string    `json:"namespace,omitempty"`
	PendingAt time.Time `json:"pending_at,omitzero"` // Original intent, stable across endpoint publications.
}

type pendingRecord struct {
	Owner     Identity  `json:"owner"`
	Origin    *Identity `json:"origin,omitempty"`
	Temporary bool      `json:"temporary,omitempty"`
	Enabled   bool      `json:"enabled"`
	Endpoint  Endpoint  `json:"endpoint"`
	Revision  uint64    `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Only a new on/off revision can override user edits to address variables.
// Endpoint publications never repeat that operation. Detach also removes the hook.
type requestAction string

const (
	requestOn      requestAction = "on"
	requestOff     requestAction = "off"
	requestSync    requestAction = "sync"
	requestRelease requestAction = "release"
	requestDetach  requestAction = "detach"
)

type Request struct {
	Revision uint64
	Action   requestAction
	Host     string
	Port     int
}

func (r Request) enabled() bool { return r.Action == requestOn || r.Action == requestSync }

type Acknowledgment struct {
	EndpointRevision uint64
	Revision         uint64
	Enabled          bool
	Port             int
	Detached         bool
	Error            int // 0 success, 1 variable update failed, 2 retry credential lookup
	AuthHash         string
}
