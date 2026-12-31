// Package tun coordinates native Mihomo listeners. It never creates a link,
// installs a policy rule, or runs a network service of its own.
package tun

import (
	"fmt"
	"os"
	"os/user"
	"strconv"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/process"
)

const ownerDirectory = "/var/lib/lazyclash/owners"

// SystemOwnerDirectory is the only slot written by the system service's
// root lifecycle hooks. Older systemd releases need its path in the unit.
const SystemOwnerDirectory = ownerDirectory + "/0"

const (
	Preparing = "preparing"
	Active    = "active"
	Closing   = "closing"
)

// VerifyNamespace binds the managed core to the namespace used for the
// operation lock, ownership records and network observations. A pathname
// Unix socket can be reached across network namespace boundaries.
func VerifyNamespace(pid int) error {
	if pid <= 1 || !process.SharesNetworkNamespace(pid) {
		return diag.New("diagnostic.tun.networkNamespace", "Cannot verify the Mihomo network namespace. Manage TUN from the same network namespace as the service.")
	}
	return nil
}

// Owner is coordination data, not a credential. In particular it is never
// used to select a process to signal, an executable, or a privileged path.
type Owner struct {
	Identity
	UID          int    `json:"uid"`
	PID          int    `json:"pid"`
	StartTicks   uint64 `json:"start_ticks"`
	Namespace    string `json:"namespace"`
	PIDNamespace string `json:"pid_namespace"`
	Boot         string `json:"boot"`
	Operation    string `json:"operation"`
	Phase        string `json:"phase"`
	Resources
	InvocationHash string     `json:"invocation_hash,omitempty"`
	RulesDigest    string     `json:"rules_digest,omitempty"`
	Previous       *Resources `json:"previous,omitempty"`
}

type Resources struct {
	Device     string `json:"device,omitempty"`
	Index      int    `json:"index,omitempty"`
	NativeName bool   `json:"native_name,omitempty"`
	Table      int    `json:"table,omitempty"`
	Rule       int    `json:"rule,omitempty"`
	Fallback   int    `json:"fallback,omitempty"`
	Redirect   bool   `json:"auto_redirect,omitempty"`
	IPv6       bool   `json:"ipv6,omitempty"`
}

func (o Owner) Account() string {
	id := strconv.Itoa(o.UID)
	if u, err := user.LookupId(id); err == nil {
		return fmt.Sprintf("%s (UID %s)", u.Username, id)
	}
	return "UID " + id
}

// ResidualError means the managed process is provably dead but its network
// resources could not be released. The durable record continues to prevent
// takeover. Ordinary proxy startup does not depend on these resources.
type ResidualError struct{ Cause error }

func (e *ResidualError) Error() string { return e.Cause.Error() }
func (e *ResidualError) Unwrap() error { return e.Cause }

type OccupiedError struct{ Owner Owner }

func (e *OccupiedError) Error() string { return e.Diagnostic().Error() }

func (e *OccupiedError) Diagnostic() error {
	if e.Owner.Device == "" {
		return diag.New("diagnostic.tun.reserved", "%s is switching TUN. Wait for that operation to finish.", e.Owner.Account())
	}
	return diag.New("diagnostic.tun.occupied", "TUN is in use by %s (%s, %s). Turn it off in that instance first.", e.Owner.Account(), e.Owner.Service, e.Owner.Device)
}

// Client is local to a single transition. Lock covers the interval from the
// conflict check through the API request, readback and durable publication.
type Client struct {
	Approval
	// StartWatch runs under the namespace lock on a newly committed
	// activation. The file reports the release of this specific session.
	StartWatch     func(Owner, *os.File) error
	Granted        bool
	CoreUID        int
	Operation      string
	lock           *os.File
	registry       registry
	expected       mihomo.TUNConfig
	current        Owner
	invocationHash string
	existingLinks  map[int]string
	pid            int
}

type registry struct {
	directory, namespace, pidNamespace, boot string
}

func (c *Client) VerifyAuthorization() error {
	if !c.Granted {
		return diag.New("diagnostic.runtime.tunAuthorization", "Authorize TUN for this user before enabling it.")
	}
	if uid := os.Geteuid(); uid != 0 {
		return c.Approval.Check(uid)
	}
	return nil
}

func (c *Client) Owns(o Owner) bool { return o.UID == os.Geteuid() && o.Identity == c.Identity }
