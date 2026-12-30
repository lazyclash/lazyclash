// Package connections tracks observations for the terminal connections page.
package connections

import (
	"slices"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

const historyLimit = 500

type Entry struct {
	Connection controller.Connection
	ClosedAt   time.Time
}

// History retains the last live sample and connections observed ending in this
// TUI session. The core does not return closed connections or their final counters.
type History struct {
	active                     map[string]*controller.Connection
	closed                     []Entry
	at                         time.Time
	observed                   bool
	installation               string
	pid                        int
	started                    uint64
	version                    string
	generation                 uint64
	hasTotals                  bool
	uploadTotal, downloadTotal int64
}

// Observe derives rates and closures from the same pair of accepted samples.
func (s *History) Observe(snapshot app.RuntimeSnapshot, receivedAt time.Time, installation string) Rates {
	at := snapshot.ObservedAt
	if at.IsZero() {
		at = receivedAt
	}
	// Version and process metadata can arrive separately. Only conflicting
	// known values establish a replacement. A hot reload keeps the process.
	started := snapshot.Service.StartTimestampMonotonic
	identityChanged := (installation != "" && s.installation != "" && installation != s.installation) ||
		(snapshot.Service.PID > 0 && s.pid > 0 && snapshot.Service.PID != s.pid) ||
		(started != 0 && s.started != 0 && started != s.started) ||
		(snapshot.RunningVersion != "" && s.version != "" && snapshot.RunningVersion != s.version)
	available := snapshot.State == "ready" && snapshot.Connections != nil
	if available && !identityChanged && s.observed && !at.After(s.at) {
		return Rates{}
	}
	totalsReset := available && s.hasTotals && (snapshot.Connections.UploadTotal < s.uploadTotal || snapshot.Connections.DownloadTotal < s.downloadTotal)
	if identityChanged || totalsReset {
		s.reset()
	}
	if installation != "" {
		s.installation = installation
	}
	if snapshot.Service.PID > 0 {
		s.pid = snapshot.Service.PID
	}
	if started != 0 {
		s.started = started
	}
	if snapshot.RunningVersion != "" {
		s.version = snapshot.RunningVersion
	}
	if !available {
		// A failed observation cannot establish that any connection ended.
		s.active = nil
		if !s.observed || at.After(s.at) {
			s.at, s.observed = at, true
		}
		return Rates{}
	}
	s.uploadTotal, s.downloadTotal, s.hasTotals = snapshot.Connections.UploadTotal, snapshot.Connections.DownloadTotal, true
	return s.observeRows(snapshot.Connections.Connections, at)
}

func (s *History) activeLifetime(c *controller.Connection) *controller.Connection {
	if row := s.active[c.ID]; row != nil && row.Start.Equal(c.Start) {
		return row
	}
	return nil
}

// Own the live rows in a single allocation. Only reuse a chain from an
// earlier owned sample, never a mutable slice from the controller.
func (s *History) observeRows(sample []controller.Connection, at time.Time) Rates {
	rows := slices.Clone(sample)
	next := make(map[string]*controller.Connection, len(rows))
	rates := Rates{values: make(map[string]Rate, min(len(s.active), len(rows)))}
	elapsed := at.Sub(s.at)
	kept := 0
	// As in the ID map, the last occurrence wins. Count each lifetime
	// once so unchanged samples do not need a second scan for closures.
	for i := len(rows) - 1; i >= 0; i-- {
		c := &rows[i]
		if next[c.ID] != nil {
			continue
		}
		next[c.ID] = c
		if prev := s.activeLifetime(c); prev != nil {
			kept++
			if !s.at.IsZero() {
				rates.record(prev, c, elapsed)
			}
			if slices.Equal(prev.Chains, c.Chains) {
				c.Chains = prev.Chains
				continue
			}
		}
		c.Chains = append([]string(nil), c.Chains...)
	}
	var ended []*controller.Connection
	if kept < len(s.active) {
		ended = make([]*controller.Connection, 0, len(s.active)-kept)
		for id, c := range s.active {
			if current := next[id]; current == nil || !current.Start.Equal(c.Start) {
				ended = append(ended, c)
			}
		}
	}
	s.active, s.at, s.observed = next, at, true
	if len(ended) > 0 {
		s.archive(ended)
	}
	return rates
}

func (s *History) archive(ended []*controller.Connection) {
	// A batch shares a timestamp. Sort pointers by ID, then copy only
	// the rows that fit in the archive so the old sample can be released.
	slices.SortFunc(ended, func(a, b *controller.Connection) int { return strings.Compare(a.ID, b.ID) })
	retained := make([]Entry, 0, min(historyLimit, len(ended)+len(s.closed)))
	for _, c := range ended[:min(historyLimit, len(ended))] {
		retained = append(retained, Entry{Connection: *c, ClosedAt: s.at})
	}
	if len(retained) == historyLimit || len(s.closed) == 0 {
		s.closed = retained
		return
	}
	endedStarts := make(map[string]time.Time, len(ended))
	for _, c := range ended {
		endedStarts[c.ID] = c.Start
	}
	for _, entry := range s.closed {
		// A lifetime that reappears updates its existing history entry.
		if start, repeated := endedStarts[entry.Connection.ID]; repeated && start.Equal(entry.Connection.Start) {
			continue
		}
		retained = append(retained, entry)
		if len(retained) == historyLimit {
			break
		}
	}
	s.closed = retained
}

func (s *History) reset() {
	*s = History{generation: s.generation + 1}
}

// Snapshot gives a paused view an independent copy of the archive.
func (s History) Snapshot() Rows {
	out := make([]Entry, len(s.closed))
	for i, entry := range s.closed {
		out[i] = Entry{Connection: cloneConnection(entry.Connection), ClosedAt: entry.ClosedAt}
	}
	return out
}

// Rows is a read-only view of the archive, ordered by observed close time.
type Rows []Entry

func (s History) Rows() Rows { return s.closed }

func (s History) Generation() uint64 { return s.generation }

// Clear removes completed connections while preserving live observations.
func (s *History) Clear() { s.closed = nil }

func (rows Rows) Find(c controller.Connection) (Entry, bool) {
	for _, entry := range rows {
		if entry.Connection.ID == c.ID && entry.Connection.Start.Equal(c.Start) {
			return entry, true
		}
	}
	return Entry{}, false
}

func cloneConnection(c controller.Connection) controller.Connection {
	c.Chains = append([]string(nil), c.Chains...)
	return c
}
