package shellproxy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type uninstallTicket struct {
	SessionID   string    `json:"session_id"`
	ReceiptID   string    `json:"receipt_id,omitempty"`
	Owner       Identity  `json:"owner"`
	Revision    uint64    `json:"revision"`
	RequestedAt time.Time `json:"requested_at"`
	Reason      string    `json:"reason,omitempty"`
}

// RequestUninstall removes the managed startup files immediately if the
// calling shell has no environment to restore. A returned session ID needs a
// worker so the calling shell can reach its prompt and acknowledge restoration.
func (m *Manager) RequestUninstall() (string, error) {
	owner, err := m.currentOwner()
	if err != nil {
		return "", err
	}
	return m.requestUninstall(owner)
}

// FinishUninstall waits for the shell's acknowledgement before removing the
// managed startup files and the detached session.
func (m *Manager) FinishUninstall(ctx context.Context, id string) error {
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		ready, err := m.uninstallReady(id)
		if err != nil {
			return err
		}
		if ready {
			break
		}
		select {
		case <-deadline.C:
			err := fmt.Errorf("uninstall pending: shell restoration was not acknowledged")
			_ = m.noteUninstallFailure(id, err)
			return err
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
	if err := m.finishDetachedSession(id); err != nil {
		_ = m.noteUninstallFailure(id, err)
		return err
	}
	return nil
}

func (m *Manager) requestUninstall(owner Identity) (string, error) {
	if !installerShell(owner.Shell) {
		return "", errUnsupportedShell
	}
	unlock, err := m.lockUninstall()
	if err != nil {
		return "", err
	}
	defer unlock()
	record, loaded, err := m.checkedLoadedSession(owner)
	if err != nil {
		return "", err
	}
	if loaded && record.Temporary {
		return "", errIntegrationChanged
	}
	ticket, ticketErr := m.findUninstallTicket(owner)
	if ticketErr != nil && !os.IsNotExist(ticketErr) {
		return "", ticketErr
	}
	plan, err := m.removalPlan(owner)
	if err != nil {
		return "", err
	}
	// Catch a startup transaction that's too large before asking a working
	// hook to detach. The worker will check the files again at the prompt.
	if loaded {
		if _, err := plan.preflight(); err != nil {
			return "", err
		}
	}
	if ticketErr == nil {
		r, err := m.readRequest(ticket.SessionID)
		if err != nil {
			return "", err
		}
		if r.Action != requestDetach || r.Revision != ticket.Revision {
			r.Revision = ticket.Revision
			r.Action, r.Port = requestDetach, 0
			if err := atomicFile(filepath.Join(m.sessionDir(ticket.SessionID), "request"), requestBytes(r)); err != nil {
				return "", err
			}
		}
		if ticket.ReceiptID != plan.Receipt.ID {
			ticket.ReceiptID = plan.Receipt.ID
			if err := jsonFile(m.uninstallTicketPath(ticket.SessionID), ticket); err != nil {
				return "", err
			}
		}
		return ticket.SessionID, nil
	}
	if loaded {
		r, err := m.readRequest(record.SessionID)
		if err != nil {
			return "", err
		}
		r.Revision = nextRevision(r.Revision)
		r.Action, r.Port = requestDetach, 0
		ticket := uninstallTicket{SessionID: record.SessionID, ReceiptID: plan.Receipt.ID, Owner: owner, Revision: r.Revision, RequestedAt: time.Now().UTC()}
		if err = jsonFile(m.uninstallTicketPath(record.SessionID), ticket); err != nil {
			return "", err
		}
		if err = atomicFile(filepath.Join(m.sessionDir(record.SessionID), "request"), requestBytes(r)); err != nil {
			return "", err
		}
		if err = os.Remove(m.pendingPath(owner)); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		return record.SessionID, nil
	}
	if plan.Shell != "" {
		if err := m.commitInstall(plan); err != nil {
			return "", err
		}
	}
	if err = os.Remove(m.pendingPath(owner)); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return "", nil
}

func (m *Manager) uninstallReady(id string) (bool, error) {
	if !validID(id) {
		return false, fmt.Errorf("invalid uninstall session")
	}
	var ticket uninstallTicket
	if err := readJSON(m.uninstallTicketPath(id), &ticket); err != nil {
		return false, err
	}
	if err := m.checkUninstallTicket(id, ticket); err != nil {
		return false, err
	}
	return m.detachAcknowledged(ticket)
}

func (m *Manager) detachAcknowledged(ticket uninstallTicket) (bool, error) {
	id := ticket.SessionID
	if m.ownerState(ticket.Owner) == ownerGone {
		return true, nil
	}
	r, err := m.readRequest(id)
	if err != nil {
		return false, err
	}
	ack, err := m.readAcknowledgment(id)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return r.Action == requestDetach && r.Revision == ticket.Revision && ack.Revision == r.Revision && !ack.Enabled && ack.Detached && ack.Error == 0, nil
}

// noteUninstallFailure keeps a bounded diagnostic for a later status/retry.
// The worker never needs to write into the interactive terminal after return.
func (m *Manager) noteUninstallFailure(id string, cause error) error {
	if !validID(id) {
		return fmt.Errorf("invalid uninstall session")
	}
	unlock, err := m.stateLock()
	if err != nil {
		return err
	}
	defer unlock()
	var ticket uninstallTicket
	if err = readJSON(m.uninstallTicketPath(id), &ticket); err != nil {
		return err
	}
	if err := m.checkUninstallTicket(id, ticket); err != nil {
		return err
	}
	if cause == nil {
		ticket.Reason = ""
	} else {
		ticket.Reason = strings.Join(strings.Fields(cause.Error()), " ")
		if len(ticket.Reason) > 512 {
			ticket.Reason = ticket.Reason[:512]
		}
	}
	return jsonFile(m.uninstallTicketPath(id), ticket)
}

func (m *Manager) uninstallTicketPath(id string) string {
	return filepath.Join(m.StateDir, "metadata", "uninstall-"+id+".json")
}

// A retry can outlive the exported session marker. Check the ticket against
// the original session before rewriting a request or accepting a dead owner.
func (m *Manager) checkUninstallTicket(id string, ticket uninstallTicket) error {
	if ticket.SessionID != id || !installerShell(ticket.Owner.Shell) || !validRevision(ticket.Revision) {
		return fmt.Errorf("invalid uninstall ticket")
	}
	dir := m.sessionDir(id)
	var record ownerRecord
	if err := readJSON(filepath.Join(dir, "owner.json"), &record); err != nil {
		// GC may already have removed the entire session after the shell exited.
		if os.IsNotExist(err) && m.ownerState(ticket.Owner) == ownerGone {
			if _, err := os.Lstat(dir); os.IsNotExist(err) {
				return nil
			}
		}
		return fmt.Errorf("cannot verify session for pending uninstall")
	}
	if record.SessionID != id || record.Owner != ticket.Owner || record.Temporary {
		return fmt.Errorf("invalid uninstall session owner")
	}
	return nil
}

func (m *Manager) findUninstallTicket(owner Identity) (uninstallTicket, error) {
	entries, err := os.ReadDir(filepath.Join(m.StateDir, "metadata"))
	if err != nil {
		return uninstallTicket{}, err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "uninstall-") || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "uninstall-"), ".json")
		if !validID(id) {
			continue
		}
		var ticket uninstallTicket
		if err := readJSON(m.uninstallTicketPath(id), &ticket); err != nil {
			return uninstallTicket{}, err
		}
		if ticket.Owner == owner {
			return ticket, m.checkUninstallTicket(id, ticket)
		}
	}
	return uninstallTicket{}, os.ErrNotExist
}

// The worker has no interactive parent. Only the verified ticket identifies
// which shell's startup files it may remove. Keep the ticket on failure.
func (m *Manager) finishDetachedSession(id string) error {
	unlock, err := m.lockUninstall()
	if err != nil {
		return err
	}
	defer unlock()
	var ticket uninstallTicket
	if err := readJSON(m.uninstallTicketPath(id), &ticket); err != nil {
		return err
	}
	if err := m.checkUninstallTicket(id, ticket); err != nil {
		return err
	}
	ready, err := m.detachAcknowledged(ticket)
	if err != nil {
		return err
	}
	if !ready {
		return fmt.Errorf("shell restoration changed; preserving uninstall ticket")
	}
	plan, err := m.removalPlan(ticket.Owner)
	if err != nil {
		return err
	}
	// Another terminal may have reinstalled or updated the integration
	// before the prompt ran. In that case only retire the detached session.
	if plan.Shell != "" && plan.Receipt.ID == ticket.ReceiptID {
		if err := m.commitInstall(plan); err != nil {
			return err
		}
	}
	dir := m.sessionDir(id)
	if err := removeSessionFiles(dir, false); err != nil {
		return err
	}
	return os.Remove(m.uninstallTicketPath(id))
}

// removeSessionFiles never follows links or removes unknown user-created data.
// Orphan cleanup is limited to generated temporary files: without owner.json,
// records with lasting meaning are deliberately preserved for diagnosis.
func removeSessionFiles(dir string, orphan bool) error {
	if err := managedDir(dir, false); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		temporary := strings.HasPrefix(name, ".lazyclash-") || strings.HasPrefix(name, "ack.") && strings.HasSuffix(name, ".tmp")
		known := name == "request" || name == "ack" || name == "endpoint" || name == "owner.json"
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || !owned(info) || !temporary && (!known || orphan) {
			return fmt.Errorf("unrecognized file in managed shell session; preserving %s", dir)
		}
	}
	// The owner record remains until all other removals finish, allowing retries.
	for _, entry := range entries {
		if entry.Name() == "owner.json" {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if !orphan {
		if err := os.Remove(filepath.Join(dir, "owner.json")); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Remove(dir)
}
