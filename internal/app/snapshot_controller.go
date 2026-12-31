package app

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/store"
)

// Concurrent clients have separate proxy counters. A completed listener
// PATCH and its undo can leave the same process and generation in place.
// Invalidate in-flight reads before dispatch, even if the reply is lost.
const controllerRevisionFile = "controller-revision"

var controllerRevisionPattern = regexp.MustCompile(`^lazyclash-[a-f0-9]{24}$`)

func (a *App) controllerRevisionLocked() ([]byte, error) {
	raw, err := store.Read(filepath.Join(a.Home, controllerRevisionFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil && !controllerRevisionPattern.Match(raw) {
		return nil, diag.New("diagnostic.runtime.invalidRevision", "invalid controller revision file; preserving it for inspection")
	}
	return raw, err
}

func (a *App) invalidateControllerReadsLocked() error {
	_, err := a.advanceControllerRevisionLocked()
	return err
}

func (a *App) advanceControllerRevisionLocked() (string, error) {
	old, err := a.controllerRevisionLocked()
	if err != nil {
		return "", err
	}
	return a.replaceControllerRevisionLocked(old)
}

func (a *App) replaceControllerRevisionLocked(old []byte) (string, error) {
	revision := "lazyclash-" + randomID()
	if err := store.Replace(filepath.Join(a.Home, controllerRevisionFile), []byte(revision), old, 0600); err != nil {
		return "", err
	}
	return revision, nil
}

// An HTTP observation is never published until its source is verified again.
type snapshotObservation struct {
	source               ConfigSource
	configSHA, binarySHA string
	controllerRevision   string
	revisions            map[proxyScope]proxyRevision
	deferPortDisable     bool

	version    string
	versionErr error
	proxies    map[string]controller.Proxy
	proxyErr   error
	groupOrder []string
	groups     []controller.Group
	members    controller.ProxyMembers
	membersErr error
	rules      <-chan []controller.Rule
	config     controller.Configuration
	configErr  error
	routed     bool
	routingErr error
}

// Mihomo can serve /configs with mixed-port 0 before binding its listeners.
// Decide before the HTTP reads so a slow response cannot age out of startup.
func (s *Snapshot) startingWithMixedPort() bool {
	started := s.Service.StartedAt
	return s.MixedPort > 0 && (started.IsZero() || s.ServiceObservedAt.Sub(started) < coreReadyTimeout)
}

func (r *snapshotObservation) matches(source ConfigSource, m manifest, revision []byte, revisions map[proxyScope]proxyRevision) bool {
	return r != nil && r.source == source && r.configSHA == m.SHA && r.binarySHA == m.BinarySHA &&
		r.controllerRevision == string(revision) && maps.Equal(r.revisions, revisions)
}

// Controller reads are best effort. Leave the caller time for mandatory
// source verification and publication, even with a shorter caller deadline.
func snapshotReadContext(ctx context.Context, reserve time.Duration) (context.Context, context.CancelFunc) {
	limit := 8 * time.Second
	if end, ok := ctx.Deadline(); ok {
		remaining := time.Until(end)
		limit = min(limit, remaining-min(remaining/4, reserve))
	}
	return context.WithTimeout(ctx, limit)
}

func (r *snapshotObservation) fetch(ctx context.Context, client controller.Client) {
	// The proxy directory can stall independently of /configs. A successful
	// configuration read still confirms the running mode and listeners.
	directory, stop := snapshotReadContext(ctx, time.Second)
	defer stop()
	r.version, r.versionErr = client.Version(directory)
	if err := directory.Err(); err != nil {
		// The directory was never requested. Do not blame it for a stalled version read.
		r.proxyErr = snapshotReadError(err, snapshotController)
	} else {
		r.proxies, r.proxyErr = client.Proxies(directory)
	}
	if r.proxyErr == nil {
		r.groups = controller.ProxyGroups(r.proxies, r.groupOrder...)
		if len(r.groups) > 0 {
			r.members, r.membersErr = readProxyMembers(directory, client, r.proxies)
		}
	}
	r.config, r.configErr = client.Configuration(ctx)
	if r.configErr != nil {
		// Never publish a port from a partially decoded response.
		r.config = controller.Configuration{}
	}
}

// Large rule sets can take over 100 ms just to transfer. Most decoding
// finishes during the mandatory source check.
const (
	rulePrefetchTimeout = 250 * time.Millisecond
	ruleDecodeWait      = 100 * time.Millisecond
)

// Finish the HTTP read before rechecking ownership. Only decoding may run
// concurrently with that check. A superseded observation has no receiver.
func (r *snapshotObservation) prefetchRules(ctx context.Context, client controller.Client) {
	quick, cancel := context.WithTimeout(ctx, rulePrefetchTimeout)
	defer cancel()
	response, err := client.FetchRules(quick)
	if err != nil {
		return
	}
	ready := make(chan []controller.Rule, 1)
	r.rules = ready
	go func() {
		rows, _ := response.Decode()
		ready <- rows
	}()
}

// Collect only the verified observation, outside the instance lock. A slow
// or invalid response leaves the usual on-entry read to the rules page.
func (r *snapshotObservation) initialRules(ctx context.Context, at time.Time) *RuleSnapshot {
	if r == nil || r.rules == nil {
		return nil
	}
	select {
	case rows := <-r.rules:
		if rows != nil {
			return &RuleSnapshot{State: "ready", Rules: rows, Source: r.source, ObservedAt: at}
		}
	case <-ctx.Done():
	case <-time.After(ruleDecodeWait):
	}
	return nil
}

func (r *snapshotObservation) apply(a *App, out *Snapshot) {
	out.RunningVersion = r.version
	if err := snapshotReadError(r.versionErr, snapshotController); err != nil {
		out.APIError, out.APIDiagnostic = err.Error(), err
	}
	if err := snapshotReadError(r.proxyErr, snapshotDirectory); err != nil {
		out.APIError, out.APIDiagnostic = err.Error(), err
	} else {
		out.Proxies, out.Groups = r.proxies, r.groups
		// Keep the group directory usable if only metadata is missing.
		out.ProxyMembers, out.ProxyMembersDiagnostic = r.members, snapshotReadError(r.membersErr, snapshotDirectory)
		out.proxyRevisions = r.revisions
		out.proxyDelayPartial = !maps.Equal(r.revisions, a.proxyRevisions())
	}
	out.Mode.Running = true
	if err := snapshotReadError(r.configErr, snapshotConfig); err != nil {
		out.Mode.Error, out.Mode.ErrorDiagnostic = err.Error(), err
		return
	}
	cfg := r.config
	out.Mode.Actual = cfg.Mode
	if r.routingErr != nil {
		// Active's boolean is not evidence of an inactive route when the query failed.
		out.TUNNetworkError = true
		out.TUNActual = nil
		out.TUNDiagnostic = diag.New("diagnostic.snapshot.tunRouting", "Mihomo has opened TUN, but its routes could not be verified: %w", r.routingErr)
	} else {
		out.TUNRuntime = cfg.TUNConfig
		actual := cfg.TUN && r.routed
		out.TUNActual = &actual
		switch {
		case cfg.TUN && !r.routed:
			out.TUNDiagnostic = diag.New("diagnostic.snapshot.tunMissing", "Mihomo has opened TUN but its routes are inactive.")
		case actual != out.TUN:
			out.TUNDiagnostic = diag.New("diagnostic.snapshot.tunMismatch", "TUN status differs from the configured state. Review TUN settings.")
		}
	}
	if out.TUNDiagnostic != nil {
		out.TUNError = out.TUNDiagnostic.Error()
	}
}
