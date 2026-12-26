package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/diag"
)

// Keep public diagnostics independent of paths, profile names and API data.
// The instance phase covers both lock acquisition and pending recovery.
var (
	snapshotInstance   = diag.New("diagnostic.snapshot.waitInstance", "waiting for the instance to become available")
	snapshotService    = diag.New("diagnostic.snapshot.inspectService", "checking the managed service")
	snapshotLocal      = diag.New("diagnostic.snapshot.readLocal", "reading local configuration")
	snapshotProxy      = diag.New("diagnostic.snapshot.syncProxy", "checking local proxy settings")
	snapshotController = diag.New("diagnostic.snapshot.readController", "reading Mihomo status")
	snapshotDirectory  = diag.New("diagnostic.snapshot.readDirectory", "reading the Mihomo proxy directory")
	snapshotConfig     = diag.New("diagnostic.snapshot.readConfig", "reading the running Mihomo configuration")
)

// Annotate only bare deadlines. Recovery diagnostics and joined failures
// already carry details that must survive a refresh.
func snapshotReadError(err, phase error) error {
	if err == context.DeadlineExceeded {
		return diag.New("diagnostic.snapshot.timeout", "%w while %s", err, phase)
	}
	return err
}
