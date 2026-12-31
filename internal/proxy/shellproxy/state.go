package shellproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/proxy"
	"github.com/nelvko/lazyclash/internal/store"
)

const pendingTTL = 7 * 24 * time.Hour

func (m *Manager) pendingPath(owner Identity) string {
	data, _ := json.Marshal(owner)
	sum := sha256.Sum256(data)
	return filepath.Join(m.StateDir, "pending", hex.EncodeToString(sum[:])+".json")
}
func (m *Manager) sessionDir(id string) string { return filepath.Join(m.StateDir, "sessions", id) }
func (m *Manager) stateLock() (func(), error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.stateLockContext(ctx)
}

func (m *Manager) stateLockContext(ctx context.Context) (func(), error) {
	if err := m.ensureState(); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(filepath.Join(m.StateDir, ".lock")); err == nil {
		if !info.Mode().IsRegular() || !owned(info) || info.Mode().Perm()&0077 != 0 {
			return nil, fmt.Errorf("unsafe shell integration lock")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return store.Lock(ctx, m.StateDir)
}

func (m *Manager) checkedLoadedSession(owner Identity) (ownerRecord, bool, error) {
	marker, present := os.LookupEnv(SessionVariable)
	if !present {
		return ownerRecord{}, false, nil
	}
	pid, id, err := parseSessionMarker(marker)
	if err != nil {
		return ownerRecord{}, false, err
	}
	if pid != owner.PID {
		return ownerRecord{}, false, nil
	}
	var record ownerRecord
	if err := readJSON(filepath.Join(m.sessionDir(id), "owner.json"), &record); err != nil {
		return ownerRecord{}, false, fmt.Errorf("loaded Shell Integration state is unavailable; preserving the current environment: %w", err)
	}
	if record.SessionID != id || record.Owner != owner {
		return ownerRecord{}, false, fmt.Errorf("invalid loaded Shell Integration owner record")
	}
	return record, true, nil
}

func (m *Manager) readPending(owner Identity) (pendingRecord, error) {
	var pending pendingRecord
	err := readJSON(m.pendingPath(owner), &pending)
	if err != nil {
		return pending, err
	}
	if pending.Owner != owner || pending.UpdatedAt.IsZero() || time.Since(pending.UpdatedAt) > pendingTTL || pending.UpdatedAt.After(time.Now().Add(time.Minute)) {
		return pendingRecord{}, os.ErrNotExist
	}
	if !validRevision(pending.Revision) {
		return pendingRecord{}, fmt.Errorf("invalid pending request revision")
	}
	return pending, nil
}

func endpointRecord(endpoint Endpoint) []byte {
	record := fmt.Appendf(nil, "1 %d %s %d", time.Now().UnixNano(), endpoint.Host, endpoint.Port)
	if endpoint.AuthHash != "" {
		// The shell reads only the header. Only the credential helper needs the path.
		record = fmt.Appendf(record, " %s\n%q", endpoint.AuthHash, endpoint.AuthConfig)
	}
	if endpoint.Bypass != "" {
		record = fmt.Appendf(record, "\nbypass %s", endpoint.Bypass)
	}
	return append(record, '\n')
}
func validEndpoint(endpoint Endpoint, enabled bool) error {
	if endpoint.Host != "127.0.0.1" || endpoint.Port < 0 || endpoint.Port > 65535 || (enabled && endpoint.Port == 0) {
		return fmt.Errorf("terminal proxy requires a valid loopback mixed port")
	}
	if value, err := proxy.NormalizeBypass(proxy.TerminalBypass, endpoint.Bypass); err != nil || value != endpoint.Bypass {
		return fmt.Errorf("invalid terminal proxy bypass list")
	}
	if len(endpoint.Namespace) > 256 || strings.ContainsAny(endpoint.Namespace, "\r\n\x00") {
		return fmt.Errorf("invalid endpoint namespace")
	}
	if (endpoint.AuthHash != "" || endpoint.AuthConfig != "") && (endpoint.Port == 0 || !validAuthHash(endpoint.AuthHash) || !filepath.IsAbs(endpoint.AuthConfig)) {
		return fmt.Errorf("invalid terminal proxy credential source")
	}
	return nil
}

func (m *Manager) Current() (Status, error) {
	s, err := m.current()
	if !s.Managed {
		for _, key := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
			if os.Getenv(key) != "" {
				s.External = true
				break
			}
		}
	}
	return s, err
}

func (m *Manager) current() (Status, error) {
	owner, err := m.currentOwner()
	if err != nil {
		s := Status{Shell: owner.Shell, State: "unsupported", Detail: err.Error()}
		s.CanStartBash = canStartBash(owner.Shell)
		return s, nil
	}
	status := Status{Shell: owner.Shell, State: "off"}
	if ticket, err := m.findUninstallTicket(owner); err == nil && ticket.SessionID != "" {
		status.Integration = "removing"
		status.Detail = "Shell Integration uninstall is pending shell restoration and cleanup"
		if ticket.Reason != "" {
			status.Detail += ": " + ticket.Reason
		}
	} else if err != nil && !os.IsNotExist(err) {
		return status, err
	}
	record, loaded, loadErr := m.checkedLoadedSession(owner)
	// A temporary Bash uses the embedded hook. An old or interrupted install
	// in the user's normal Bash startup files has no bearing on this session.
	if !loaded || !record.Temporary {
		installation, err := m.installationState(owner.Shell)
		if status.Integration != "removing" && loadErr == nil {
			status.Integration = installation
			if errors.Is(err, ErrInstallPending) {
				status.Integration = "incomplete"
			}
		}
		// Startup file failures must not hide a verified running hook.
		if err != nil && installation != "conflict" && !loaded {
			return status, err
		}
		status.Installed = installation == "installed"
		if !status.Installed {
			status.State = installation
			if err != nil {
				status.Detail, status.Diagnostic = err.Error(), err
			}
		}
	}
	if loadErr != nil {
		status.State = "error"
		status.Diagnostic = diag.New("diagnostic.shell.sessionRead", "Could not verify the current shell session: %w", loadErr)
		status.Detail = status.Diagnostic.Error()
		return status, nil
	}
	if loaded {
		status.Loaded, status.SessionID = true, record.SessionID
		session, err := m.loadedStatus(status)
		// The startup script may need repair even while the running hook
		// still works. Keep the repair action available for unreadable old
		// protocols, without losing verified ownership or the current intent.
		if status.State == "outdated" {
			session.State, session.RevisionOnly = "outdated", false
			if err != nil {
				session.Detail, session.Diagnostic = err.Error(), err
			}
			return session, nil
		}
		return session, err
	}
	pending, err := m.readPending(owner)
	// A missing or outdated script cannot be sourced, but removal still
	// cancels the current terminal's pending activation. Show that impact.
	if status.State == "incomplete" || status.State == "outdated" || status.State == "conflict" {
		if err == nil {
			status.Pending, status.Desired, status.Revision = true, pending.Enabled, pending.Revision
		}
		return status, nil
	}
	if err == nil {
		status.Pending = true
		status.Desired = pending.Enabled
		status.Revision = pending.Revision
		status.MixedPort = pending.Endpoint.Port
		if pending.Enabled {
			status.State = "pending"
			status.ActivationCommand = m.ActivationCommand(owner.Shell)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return status, err
	}
	if status.Integration == "installed" && !status.Desired {
		status.LoadCommand = m.ActivationCommand(owner.Shell)
	}
	return status, nil
}

func (m *Manager) loadedStatus(status Status) (Status, error) {
	request, err := m.readRequest(status.SessionID)
	if err != nil {
		return status, err
	}
	status.Desired = request.enabled()
	status.Revision = request.Revision
	status.MixedPort = request.Port
	ack, ackErr := m.readAcknowledgment(status.SessionID)
	// Ownership survives user edits and a lost endpoint. It is distinct
	// from both the next request and what the process actually inherited.
	status.Managed = ackErr == nil && ack.Enabled
	endpointData, err := privateRead(filepath.Join(m.sessionDir(status.SessionID), "endpoint"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return status, err
	}
	var endpoint Endpoint
	var endpointRevision uint64
	if err == nil {
		endpoint, endpointRevision, err = parseEndpoint(endpointData)
		if err == nil && request.Port != 0 && endpoint.Port == 0 {
			err = fmt.Errorf("enabled terminal proxy has no mixed port")
		}
	}
	if err != nil {
		// Only the owner and request authorize off. A missing or damaged
		// private endpoint can be replaced under the lock by Set.
		status.State = "error"
		status.Diagnostic = diag.New("diagnostic.shell.sessionRead", "Could not verify the current shell session: %w", err)
		status.Detail = status.Diagnostic.Error()
		return status, nil
	}
	if request.enabled() && request.Port == 0 {
		status.State = "waiting"
		return status, nil
	}
	if request.enabled() {
		status.MixedPort = endpoint.Port
	}
	if ackErr != nil && !errors.Is(ackErr, os.ErrNotExist) {
		status.State = "error"
		status.Detail, status.Diagnostic = ackErr.Error(), ackErr
		return status, nil
	}
	if ackErr == nil {
		status.HookConfirmed = true
		status.Applied = ack.Enabled && ack.Error == 0 && appliedEnvironment(status.SessionID, ack.Port, ack.AuthHash, endpoint.Bypass)
		// An earlier failure does not describe a new request or endpoint.
		if ack.Error != 0 && ack.Revision == request.Revision && (!request.enabled() || ack.EndpointRevision == endpointRevision) {
			status.State = "error"
			if ack.Error == 2 {
				status.Diagnostic = diag.New("diagnostic.shell.credentialRead", "The shell could not read the proxy credentials. It will retry at the next prompt.")
			} else {
				status.Diagnostic = diag.New("diagnostic.shell.hookFailed", "The shell could not update proxy variables. Check for read-only variables.")
			}
			status.Detail = status.Diagnostic.Error()
			return status, nil
		}
		if request.Action == requestDetach && ack.Detached {
			status.State = "off"
			return status, nil
		}
		matches := ack.Enabled == request.enabled() && (!request.enabled() || ack.Port == status.MixedPort && ack.AuthHash == endpoint.AuthHash)
		if ack.Revision == request.Revision && matches {
			if !request.enabled() {
				status.State = "off"
				return status, nil
			}
			// Bypass-only publications change the endpoint, not the request.
			// Wait for the hook before attributing the old list to a user edit.
			if ack.EndpointRevision != endpointRevision {
				status.State, status.Applied = "syncing", false
				return status, nil
			}
			if status.Applied {
				status.State = "on"
				return status, nil
			}
			// A successful receipt does not imply that the caller still
			// exports the same values.
			status.State = "customized"
			return status, nil
		}
		// Preserve the pending protocol state until the hook acknowledges
		// this revision. A matching older receipt can still prove that
		// returning to the prompt will not switch the proxy.
		status.RevisionOnly = request.Action != requestOff && request.Action != requestDetach && !ack.Detached && ack.Revision < request.Revision && matches && (!request.enabled() || status.Applied)
	}
	if request.enabled() {
		status.State = "enabling"
	} else {
		status.State = "disabling"
	}
	return status, nil
}

func appliedEnvironment(sessionID string, port int, authHash, custom string) bool {
	address := fmt.Sprintf("127.0.0.1:%d", port)
	if authHash != "" {
		u, err := url.Parse(os.Getenv("http_proxy"))
		if err != nil || u.User == nil || proxyUserHash(u.User) != authHash {
			return false
		}
		address = u.User.String() + "@" + address
	}
	http, socks := "http://"+address, "socks5h://"+address
	for _, name := range []string{"http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY"} {
		if os.Getenv(name) != http {
			return false
		}
	}
	for _, name := range []string{"all_proxy", "ALL_PROXY"} {
		if os.Getenv(name) != socks {
			return false
		}
	}
	base, ok := strings.CutPrefix(os.Getenv("LAZYCLASH_SHELL_BYPASS_BASE"), sessionID+"|")
	if !ok {
		return false
	}
	want := proxy.EffectiveTerminalBypass(base, custom)
	return os.Getenv("no_proxy") == want && os.Getenv("NO_PROXY") == want
}

func (m *Manager) readRequest(id string) (Request, error) {
	data, err := privateRead(filepath.Join(m.sessionDir(id), "request"))
	if err != nil {
		return Request{}, err
	}
	return parseRequest(data)
}
func (m *Manager) readAcknowledgment(id string) (Acknowledgment, error) {
	data, err := privateRead(filepath.Join(m.sessionDir(id), "ack"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Acknowledgment{}, err
		}
		return Acknowledgment{}, diag.New("diagnostic.shell.ackRead", "Could not read the shell acknowledgment: %w", err)
	}
	ack, err := parseACK(data)
	if err != nil {
		// A malformed record is not a failure report. Do not echo untrusted fields.
		return Acknowledgment{}, diag.New("diagnostic.shell.ackInvalid", "The shell acknowledgment is invalid. The proxy variable changes could not be verified.")
	}
	return ack, nil
}

func (m *Manager) Set(enabled bool, endpoint Endpoint) error {
	if enabled {
		return m.set(requestOn, endpoint)
	}
	return m.set(requestOff, endpoint)
}

// CancelEnable revokes an unacknowledged activation. A shell that has not
// taken control must leave even inherited addresses alone.
func (m *Manager) CancelEnable(endpoint Endpoint) error {
	return m.set(requestRelease, endpoint)
}

func (m *Manager) set(action requestAction, endpoint Endpoint) error {
	enabled := action == requestOn
	owner, err := m.currentOwner()
	if err != nil {
		return err
	}
	if err = validEndpoint(endpoint, enabled); err != nil {
		return err
	}
	unlock, err := m.stateLock()
	if err != nil {
		return err
	}
	defer unlock()
	if ticket, err := m.findUninstallTicket(owner); err == nil && ticket.SessionID != "" {
		return fmt.Errorf("Shell Integration uninstall is pending; finish the pending uninstall before changing the terminal proxy")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	record, loaded, loadErr := m.checkedLoadedSession(owner)
	if loadErr != nil {
		return loadErr
	}
	if enabled && !loaded {
		installed, err := m.Installation(owner.Shell)
		if err != nil {
			return err
		}
		if !installed {
			return fmt.Errorf("Shell Integration is not installed")
		}
	}
	m.gcLocked()
	if loaded {
		request, err := m.readRequest(record.SessionID)
		if err != nil {
			return err
		}
		request.Revision = nextRevision(request.Revision)
		request.Action = action
		request.Host = endpoint.Host
		request.Port = 0
		if enabled {
			request.Port = endpoint.Port
		}
		dir := m.sessionDir(record.SessionID)
		if record.Namespace != endpoint.Namespace {
			record.Namespace = endpoint.Namespace
			if err = jsonFile(filepath.Join(dir, "owner.json"), record); err != nil {
				return err
			}
		}
		if err = atomicFile(filepath.Join(dir, "endpoint"), endpointRecord(endpoint)); err != nil {
			return err
		}
		if err = atomicFile(filepath.Join(dir, "request"), requestBytes(request)); err != nil {
			return err
		}
		// A new interactive request supersedes a failed first source in
		// this shell. It does not acknowledge the parent shell's request.
		return m.finishPending(record, false)
	}
	pending, err := m.readPending(owner)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	pending.Owner = owner
	pending.Origin = nil
	pending.Enabled = enabled
	pending.Endpoint = endpoint
	pending.Revision = nextRevision(pending.Revision)
	pending.UpdatedAt = time.Now().UTC()
	return jsonFile(m.pendingPath(owner), pending)
}

// Attach creates a session on first source. Repeated source reuses the
// session held by the shell without calling the helper again.
func (m *Manager) Attach(shell string, pid int, namespace string) (Attachment, error) {
	owner, err := m.sourceOwner(shell, pid)
	if err != nil {
		return Attachment{}, err
	}
	unlock, err := m.stateLock()
	if err != nil {
		return Attachment{}, err
	}
	defer unlock()
	m.gcLocked()
	id, err := randomID()
	if err != nil {
		return Attachment{}, err
	}
	pending, err := m.readPending(owner)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Attachment{}, err
	}
	waiting := errors.Is(err, os.ErrNotExist) && namespace != ""
	endpoint := pending.Endpoint
	if waiting {
		endpoint.Namespace = namespace
	}
	if endpoint.Host == "" {
		endpoint.Host = "127.0.0.1"
	}
	if err = validEndpoint(endpoint, pending.Enabled); err != nil {
		return Attachment{}, err
	}
	revision := pending.Revision
	if revision == 0 {
		revision = 1
	}
	record := ownerRecord{SessionID: id, Owner: owner, Temporary: pending.Temporary, Namespace: endpoint.Namespace, PendingAt: pending.UpdatedAt}
	dir := m.sessionDir(id)
	if err = secureDir(dir); err != nil {
		return Attachment{}, err
	}
	if err = jsonFile(filepath.Join(dir, "owner.json"), record); err != nil {
		return Attachment{}, err
	}
	if err = atomicFile(filepath.Join(dir, "endpoint"), endpointRecord(endpoint)); err != nil {
		return Attachment{}, err
	}
	// Nothing was managed before the first source. In particular, loading
	// after canceling an activation must not clear the parent's addresses.
	request := Request{Revision: revision, Action: requestRelease, Host: endpoint.Host}
	if pending.Enabled {
		request.Action, request.Port = requestOn, endpoint.Port
	} else if waiting {
		request.Action = requestSync
	}
	if err = atomicFile(filepath.Join(dir, "request"), requestBytes(request)); err != nil {
		return Attachment{}, err
	}
	// The durable intent is retained until the hook ACKs successful synchronization.
	// GC removes the pending request only after successful synchronization.
	return Attachment{id, dir, filepath.Join(dir, "endpoint")}, nil
}

// A helper running in a command substitution must still belong to the shell
// that owns the session, even if a child inherited its exported session ID.
func (m *Manager) sourceSession(id string) (ownerRecord, error) {
	var record ownerRecord
	if !validID(id) {
		return record, fmt.Errorf("invalid shell session")
	}
	if err := readJSON(filepath.Join(m.sessionDir(id), "owner.json"), &record); err != nil {
		return record, err
	}
	owner, err := m.sourceOwner(record.Owner.Shell, record.Owner.PID)
	if err != nil {
		return record, err
	}
	if owner != record.Owner || record.SessionID != id {
		return record, fmt.Errorf("shell session owner changed")
	}
	return record, nil
}

// FinalizeAttach is called once after source has synchronized and acknowledged.
// Prompt hooks never invoke it. A failed application deliberately keeps pending.
func (m *Manager) FinalizeAttach(id string) error {
	record, err := m.sourceSession(id)
	if err != nil {
		return err
	}
	unlock, err := m.stateLock()
	if err != nil {
		return err
	}
	defer unlock()
	return m.finalizeAttach(record)
}

func (m *Manager) finalizeAttach(record ownerRecord) error {
	ack, err := m.readAcknowledgment(record.SessionID)
	if err != nil {
		return err
	}
	request, err := m.readRequest(record.SessionID)
	if err != nil {
		return err
	}
	if ack.Error != 0 || ack.Revision != request.Revision || ack.Enabled != request.enabled() || ack.Detached {
		return fmt.Errorf("shell has not acknowledged successful initialization")
	}
	return m.finishPending(record, ack.Enabled)
}

// An endpoint publication can advance a pending revision while the attached
// hook keeps its request revision. Only a new user intent changes UpdatedAt.
func (m *Manager) finishPending(record ownerRecord, activated bool) error {
	if record.PendingAt.IsZero() {
		return nil
	}
	p, err := m.readPending(record.Owner)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !p.UpdatedAt.Equal(record.PendingAt) {
		return nil
	}
	if activated && p.Origin != nil {
		original, err := m.readPending(*p.Origin)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && original.Revision == p.Revision && original.UpdatedAt.Equal(p.UpdatedAt) &&
			original.Enabled == p.Enabled && original.Endpoint == p.Endpoint {
			if err := os.Remove(m.pendingPath(original.Owner)); err != nil {
				return err
			}
		}
	}
	return os.Remove(m.pendingPath(p.Owner))
}

// PublishEndpoint changes port information for existing sessions in this scope;
// disabling the mixed listener restores those shells at their next prompt.
func (m *Manager) PublishEndpoint(ctx context.Context, endpoint Endpoint) error {
	if err := validEndpoint(endpoint, false); err != nil {
		return err
	}
	return m.publish(ctx, endpoint.Namespace, func(Endpoint) Endpoint { return endpoint })
}

// PublishBypass updates the active and pending records without requiring a new
// listener probe or changing the port of any session.
func (m *Manager) PublishBypass(namespace, bypass string) error {
	return m.publish(context.Background(), namespace, func(previous Endpoint) Endpoint {
		previous.Bypass = bypass
		return previous
	})
}

func (m *Manager) publish(ctx context.Context, namespace string, next func(Endpoint) Endpoint) error {
	if _, err := os.Lstat(filepath.Join(m.StateDir, "sessions")); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	// Respect cancellation while waiting. Once publication starts, finish the
	// pass so existing and pending sessions see the same change.
	wait, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	unlock, err := m.stateLockContext(wait)
	if err != nil {
		return err
	}
	defer unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(m.StateDir, "sessions"))
	if err != nil {
		return err
	}
	// A broken record must not prevent other terminals from receiving an
	// update or a release. Report failures after visiting the whole scope.
	var failures []error
	for _, entry := range entries {
		if !entry.IsDir() || !validID(entry.Name()) {
			continue
		}
		var owner ownerRecord
		if err := readJSON(filepath.Join(m.sessionDir(entry.Name()), "owner.json"), &owner); err != nil {
			continue
		}
		if owner.SessionID != entry.Name() || owner.Namespace != namespace || m.ownerState(owner.Owner) != ownerLive {
			continue
		}
		if err := m.publishSession(entry.Name(), namespace, next); err != nil {
			failures = append(failures, err)
		}
	}

	pendingEntries, err := os.ReadDir(filepath.Join(m.StateDir, "pending"))
	if err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, entry := range pendingEntries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(m.StateDir, "pending", entry.Name())
		var p pendingRecord
		if readJSON(path, &p) != nil || !validRevision(p.Revision) || p.Endpoint.Namespace != namespace ||
			path != m.pendingPath(p.Owner) || m.ownerState(p.Owner) != ownerLive {
			continue
		}
		endpoint := next(p.Endpoint)
		if err := validEndpoint(endpoint, false); err != nil {
			failures = append(failures, err)
			continue
		}
		if p.Endpoint == endpoint {
			continue
		}
		p.Endpoint = endpoint
		if endpoint.Port == 0 {
			p.Enabled = false
		}
		p.Revision = nextRevision(p.Revision)
		if err := jsonFile(path, p); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (m *Manager) publishSession(id, namespace string, next func(Endpoint) Endpoint) error {
	path := filepath.Join(m.sessionDir(id), "endpoint")
	raw, err := privateRead(path)
	var previous Endpoint
	if err == nil {
		previous, _, err = parseEndpoint(raw)
	}
	if err != nil {
		previous = Endpoint{}
	}
	previous.Namespace = namespace
	endpoint := next(previous)
	// A full publication can rebuild a missing or damaged endpoint. A
	// bypass-only save needs its original port and authentication settings.
	if endpoint.Host == "" {
		return err
	}
	if err := validEndpoint(endpoint, false); err != nil {
		return err
	}
	if endpoint.Port == 0 {
		req, err := m.readRequest(id)
		if err != nil {
			return err
		}
		// A new shell waiting for its first live endpoint keeps its intent.
		if req.enabled() && req.Port != 0 {
			req.Action, req.Port = requestRelease, 0
			req.Revision = nextRevision(req.Revision)
			if err := atomicFile(filepath.Join(m.sessionDir(id), "request"), requestBytes(req)); err != nil {
				return err
			}
		}
	}
	if previous == endpoint {
		return nil
	}
	return atomicFile(path, endpointRecord(endpoint))
}

func (m *Manager) gcLocked() {
	entries, _ := os.ReadDir(filepath.Join(m.StateDir, "pending"))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(m.StateDir, "pending", entry.Name())
		var p pendingRecord
		if readJSON(path, &p) != nil {
			continue
		}
		if m.ownerState(p.Owner) == ownerGone || time.Since(p.UpdatedAt) > pendingTTL {
			_ = os.Remove(path)
		}
	}
	m.sweepSessions("", len(entries) != 0)
}

// A removal only needs to finalize successful activations for that shell.
// Leave unrelated and stale session cleanup to normal garbage collection.
func (m *Manager) sweepSessions(shell string, pending bool) {
	sessions, _ := os.ReadDir(filepath.Join(m.StateDir, "sessions"))
	for _, entry := range sessions {
		if !entry.IsDir() || !validID(entry.Name()) {
			continue
		}
		dir := m.sessionDir(entry.Name())
		var owner ownerRecord
		if err := readJSON(filepath.Join(dir, "owner.json"), &owner); err != nil {
			if shell == "" && os.IsNotExist(err) {
				_ = removeSessionFiles(dir, true)
			}
			continue
		}
		if shell != "" && (owner.Owner.Shell != shell || owner.Temporary) {
			continue
		}
		if owner.SessionID != entry.Name() || owner.Owner.PID <= 1 || owner.Owner.Start == "" || owner.Owner.BootID == "" || owner.Owner.TTY == 0 {
			continue
		}
		switch m.ownerState(owner.Owner) {
		case ownerGone:
			if shell == "" {
				_ = removeSessionFiles(dir, false)
			}
		case ownerLive:
			if pending && !owner.PendingAt.IsZero() {
				_ = m.finalizeAttach(owner)
			}
		}
	}
}

func (m *Manager) currentOwner() (Identity, error) {
	if m.caller != nil {
		return m.caller()
	}
	return callerIdentity()
}
func (m *Manager) sourceOwner(shell string, pid int) (Identity, error) {
	if m.attachCaller != nil {
		return m.attachCaller(shell, pid)
	}
	return attachIdentity(shell, pid)
}
func (m *Manager) ownerState(owner Identity) ownerState {
	if m.liveness != nil {
		return m.liveness(owner)
	}
	return ownerLiveness(owner)
}

// ResolveDefault commits a live endpoint only while the original wait still exists.
// An explicit session change takes precedence over an in-flight probe.
func (m *Manager) ResolveDefault(ctx context.Context, endpoint Endpoint) error {
	if err := validEndpoint(endpoint, true); err != nil {
		return err
	}
	owner, err := m.currentOwner()
	if err != nil {
		return err
	}
	unlock, err := m.stateLockContext(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	record, ok, err := m.checkedLoadedSession(owner)
	if err != nil {
		return err
	}
	if !ok || record.Namespace != endpoint.Namespace {
		return fmt.Errorf("waiting shell instance changed")
	}
	request, err := m.readRequest(record.SessionID)
	if err != nil {
		return err
	}
	if request.Action != requestSync || request.Port != 0 {
		return nil
	}
	dir := m.sessionDir(record.SessionID)
	if err := atomicFile(filepath.Join(dir, "endpoint"), endpointRecord(endpoint)); err != nil {
		return err
	}
	request.Port = endpoint.Port
	request.Revision = nextRevision(request.Revision)
	return atomicFile(filepath.Join(dir, "request"), requestBytes(request))
}
