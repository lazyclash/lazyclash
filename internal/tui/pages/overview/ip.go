package overview

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/netprobe"
)

type ipState struct {
	info            netprobe.IPInfo
	loading, failed bool
	checkedAt       time.Time
	request         uint64
	cancel          context.CancelFunc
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
}

func (m *Model) clearLookups() {
	m.ipInfo.clearResult()
	m.websiteTests.clear()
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
	if busy || s.loading || (!force && !s.checkedAt.IsZero()) {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	s.cancel, s.loading = cancel, true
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
	s.checkedAt, s.failed = time.Now(), msg.err != nil
	s.info = msg.info
}

func (o View) IPRefreshAvailable() bool {
	return !o.Busy && !o.ipInfo.loading && ProxyAvailable(o.Snapshot)
}
