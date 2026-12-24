package profile

import (
	"context"
	"io"
	"sync"
	"time"
)

// SourceProgress exposes no address, headers or body. A direct request and
// its proxy retry share a context, but each has its own clock and byte count.
type SourceProgress struct {
	Started         time.Time
	Attempt         int
	Received, Total int64
}

type sourceTrackerKey struct{}

type sourceTracker struct {
	mu    sync.Mutex
	value SourceProgress
}

// TrackSource observes the sequential HTTP attempts for a single import.
func TrackSource(ctx context.Context) (context.Context, func() SourceProgress) {
	t := new(sourceTracker)
	return context.WithValue(ctx, sourceTrackerKey{}, t), func() SourceProgress {
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.value
	}
}

func (t *sourceTracker) start() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value = SourceProgress{Started: time.Now(), Attempt: t.value.Attempt + 1}
}

func (t *sourceTracker) finish() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value.Started = time.Time{}
}

func (t *sourceTracker) body(r io.Reader, total int64) io.Reader {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value.Total = total
	return io.TeeReader(r, t)
}

func (t *sourceTracker) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.value.Received += int64(len(p))
	return len(p), nil
}
