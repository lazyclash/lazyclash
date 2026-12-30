package overview

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/tui/internal/proxyroute"
	"github.com/nelvko/lazyclash/internal/tui/internal/routemode"
)

type ipState struct {
	info            netprobe.IPInfo
	loading, failed bool
	refreshRequired bool
	checkedAt       time.Time
	request         uint64
	cancel          context.CancelFunc

	// Empty for verified routes. A refresh leaves the previous IP visible
	// until the new result arrives, so the two generations can differ.
	generation, requestGeneration string
}

type IPResult struct {
	request uint64
	info    netprobe.IPInfo
	err     error
}

func ProxyAvailable(s app.Snapshot) bool {
	return s.Installed && s.Service.Active && s.Service.State == "active" && s.ServiceError == "" &&
		(s.MixedPort > 0 || s.RuntimeSettings.HTTPPort > 0 || s.RuntimeSettings.SOCKSPort > 0)
}

type proxyRoute struct {
	pid                   int
	started, restarts     uint64
	profile, recipe, mode string
	groups                []groupRoute
	unverified            string
}

// A provider can replace a selected adapter without changing its name.
// Static adapters are already covered by the pinned recipe.
type groupRoute struct {
	group, node  string
	resolved     bool
	provider, id string
	updated      time.Time
}

func (r *proxyRoute) observeGroups(s *app.Snapshot) bool {
	next := make([]groupRoute, len(s.Groups))
	changed := r.groups != nil && len(r.groups) != len(next)
	for i, g := range s.Groups {
		member, ok := s.ProxyMembers.Lookup(s.Proxies, g.Name, g.Now)
		choice := groupRoute{group: g.Name, node: g.Now, resolved: ok && s.ProxyMembersDiagnostic == nil}
		if choice.resolved && member.Provider != "" {
			choice.provider, choice.id = member.Provider, member.Proxy.ID
			if choice.id == "" {
				choice.updated = member.ProviderUpdatedAt.UTC()
			}
		}
		if i < len(r.groups) {
			old := r.groups[i]
			switch {
			case old.group != choice.group || old.node != choice.node:
				changed = true
			case !choice.resolved:
				// Preserve the last observation across a partial provider read.
				choice = old
			case old.resolved && old != choice:
				changed = true
			}
		}
		next[i] = choice
	}
	r.groups = next
	return changed
}

// The pinned profile, mode and proxy groups come from independent reads.
func (r *proxyRoute) observeRoute(snapshot app.Snapshot) bool {
	if !ProxyAvailable(snapshot) {
		return false
	}
	changed := r.profile != snapshot.Applied || r.recipe != snapshot.AppliedRecipeHash
	if changed {
		r.profile, r.recipe = snapshot.Applied, snapshot.AppliedRecipeHash
		r.mode, r.groups = "", nil
	}
	if mode := snapshot.Mode.Actual; mode != "" && snapshot.Mode.Error == "" {
		changed = changed || (r.mode != "" && r.mode != mode)
		r.mode = mode
	}
	if snapshot.APIError == "" || snapshot.Groups != nil {
		changed = r.observeGroups(&snapshot) || changed
	}
	return changed
}

func (s *ipState) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.loading = false
}

func (s *ipState) clearResult() {
	s.stop()
	s.info, s.checkedAt, s.failed = netprobe.IPInfo{}, time.Time{}, false
	s.generation, s.requestGeneration = "", ""
	s.refreshRequired = false
}

func (m *Model) clearLookups() {
	m.ipInfo.clearResult()
	m.websiteTests.clear()
}

// A successful write confirms the new route even if the following dashboard
// read is partial. Remember the confirmed choice so a later complete read
// does not repeat the same lookup.
func (m *Model) ModeApplied(mode string) {
	m.route.mode = mode
	m.clearLookups()
}

func (m *Model) NodeSelected(group, node string) {
	for i, choice := range m.route.groups {
		if choice.group == group {
			m.route.groups[i] = groupRoute{group: group, node: node}
			break
		}
	}
	m.clearLookups()
}

// Neither the write response nor the directory proves which node is active.
// Rules can send different probes to different groups. Only a known direct
// route or an independent GLOBAL path rules out this change.
func (m *Model) NodeUnconfirmed(previous *app.Snapshot, group string) {
	switch routemode.Observed(*previous) {
	case "direct":
		return
	case "global":
		if _, root, ok := proxyroute.Group(previous, "GLOBAL"); ok && group != root.Name {
			path := proxyroute.Selected(previous, root)
			// The last name on a resolved path is an endpoint, even
			// when a provider node shares its name with a group.
			if n := len(path.Names); path.Issue == "" && n > 0 && !slices.Contains(path.Names[:n-1], group) {
				return
			}
		}
	}
	m.clearLookups()
	m.ipInfo.refreshRequired = true
}

// A provider update can take effect even if its reply or the following
// member read is lost. The regular service heartbeat does not read members.
func (m *Model) ProviderUpdated(name string) {
	if name == "" {
		return
	}
	// A failed first directory read leaves the selected source unknown.
	// A successful read with no groups records a non-nil empty slice.
	if m.route.groups == nil {
		m.clearLookups()
		return
	}
	for _, choice := range m.route.groups {
		if choice.provider == name || !choice.resolved && choice.node != "" {
			m.clearLookups()
			return
		}
	}
}

// A heartbeat can identify a hot reload without knowing its route. Keep
// the verified measurements for recovery, but distinguish probes the user
// starts after the new generation's full read fails.
func (m *Model) ObserveProbeSource(known, live app.ConfigSource, stale, failed bool) {
	// Another reload clears the previous read error while its check runs.
	if stale && (failed || m.route.unverified != "") &&
		known.Generation != "" && live.Generation != "" && known.Generation != live.Generation &&
		known.Installation != "" && known.Installation == live.Installation &&
		known.PID > 0 && known.PID == live.PID && known.Started != 0 && known.Started == live.Started {
		m.route.unverified = live.Generation
		return
	}
	if m.route.unverified == "" {
		return
	}
	m.route.unverified = ""
	// ObserveRoute already cleared changed routes. Only promote measurements
	// from the recovered generation, never those from a rolled-back one.
	if m.ipInfo.generation == known.Generation {
		m.ipInfo.generation = ""
	}
	if m.ipInfo.requestGeneration == known.Generation {
		m.ipInfo.requestGeneration = ""
	}
	for url, row := range m.websiteTests.rows {
		if row.generation == known.Generation {
			row.generation = ""
			m.websiteTests.rows[url] = row
		}
	}
}

func (m *Model) ObserveCore(snapshot app.Snapshot) {
	service := snapshot.Service
	if !ProxyAvailable(snapshot) || m.route.pid != service.PID ||
		m.route.started != service.StartTimestampMonotonic || m.route.restarts != service.Restarts {
		m.clearLookups()
		m.route = proxyRoute{pid: service.PID, started: service.StartTimestampMonotonic, restarts: service.Restarts}
	}
}

func (m *Model) ObserveRoute(snapshot app.Snapshot) {
	m.ObserveCore(snapshot)
	if m.route.observeRoute(snapshot) {
		m.clearLookups()
	}
}

func (m *Model) SyncIP(ctx context.Context, lookup func(context.Context) (netprobe.IPInfo, error), snapshot app.Snapshot, ready, active, busy, force bool) tea.Cmd {
	m.ObserveCore(snapshot)
	s := &m.ipInfo
	if !ready || !ProxyAvailable(snapshot) {
		return nil
	}
	if !active || ctx.Err() != nil {
		s.stop()
		return nil
	}
	if busy || s.loading || (!force && (s.refreshRequired || !s.checkedAt.IsZero())) {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	s.cancel, s.loading = cancel, true
	s.requestGeneration = m.route.unverified
	s.request++
	id := s.request
	return func() tea.Msg {
		info, err := lookup(ctx)
		return IPResult{request: id, info: info, err: err}
	}
}

func (m *Model) AcceptIP(msg IPResult) {
	s := &m.ipInfo
	if !s.loading || msg.request != s.request {
		return
	}
	s.stop()
	// A rolled-back request cannot replace the last verified IP.
	// Without a previous result, leave a manual retry instead of polling.
	if s.requestGeneration != "" && s.requestGeneration != m.route.unverified {
		s.refreshRequired = s.checkedAt.IsZero()
		return
	}
	s.checkedAt, s.failed = time.Now(), msg.err != nil
	s.info, s.generation = msg.info, s.requestGeneration
	s.refreshRequired = false
}

func (o View) IPRefreshAvailable() bool {
	return !o.Busy && !o.ipInfo.loading && ProxyAvailable(o.Snapshot)
}
