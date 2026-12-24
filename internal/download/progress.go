package download

import (
	"context"
	"io"
	"os"
	"time"
)

// FileStatus reports a file's preparation state. An empty status is an ordinary
// byte-count update. A staged file still needs publication by the caller.
type FileStatus string

const (
	FileStaged    FileStatus = "staged"
	FileComplete  FileStatus = "complete"
	FileFailed    FileStatus = "failed"
	FileTimedOut  FileStatus = "timeout"
	FileCancelled FileStatus = "cancelled"
	FileSkipped   FileStatus = "skipped"
)

type Progress struct {
	Stage             string
	Downloaded, Total int64
	BytesPerSecond    float64
	Detail            string
	Method            string // Client route name for managed GeoData, never a URL.
	FileStatus        FileStatus
	Sample            bool // Periodic byte count, even when it happens to reach Total.
}

// ProgressWriter tracks byte counts and rate without reading ahead.
type ProgressWriter struct {
	writer   io.Writer
	progress Progress
	report   func(Progress)
	offset   int64
	started  time.Time
	last     time.Time
	writeErr error
}

func NewProgressWriter(w io.Writer, started time.Time, initial Progress, report func(Progress)) *ProgressWriter {
	initial.Sample = true
	return &ProgressWriter{writer: w, progress: initial, report: report, offset: initial.Downloaded, started: started, last: started}
}

func (w *ProgressWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.writeErr = err
	w.progress.Downloaded += int64(n)
	now := time.Now()
	if w.report != nil && now.Sub(w.last) >= 100*time.Millisecond {
		w.last = now
		w.progress.BytesPerSecond = float64(w.progress.Downloaded-w.offset) / now.Sub(w.started).Seconds()
		w.report(w.progress)
	}
	return n, err
}

// WriteError distinguishes a local writer failure from a response read error.
func (w *ProgressWriter) WriteError() error { return w.writeErr }

// WatchFile samples the current file size even when the response stalls.
// Call stop before a final report or switching files. It joins the reporter.
func WatchFile(ctx context.Context, p Progress, stat func() (os.FileInfo, error), report func(Progress)) (stop func()) {
	if report == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		// Compare with two ticks ago so bursty writes don't alternate
		// between twice the actual rate and zero every half second.
		type sample struct {
			at   time.Time
			size int64
		}
		last := sample{at: time.Now()}
		base := last
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				info, err := stat()
				now := time.Now()
				if err != nil || !info.Mode().IsRegular() {
					last = sample{at: now}
					base = last
					if p.Sample {
						p.Sample, p.Downloaded, p.BytesPerSecond = false, 0, 0
						report(p)
					}
					continue
				}
				size := info.Size()
				if size < last.size {
					last.size = 0
					base = last
				}
				p.Sample, p.Downloaded = true, size
				p.BytesPerSecond = float64(size-base.size) / now.Sub(base.at).Seconds()
				report(p)
				base, last = last, sample{at: now, size: size}
			}
		}
	}()
	return func() {
		cancel()
		<-done // No samples from the old file after a switch or validation exit.
	}
}
