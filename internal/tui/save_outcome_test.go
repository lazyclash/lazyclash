package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/localproxy"
)

type bypassReadProbe struct {
	*bypassSaveBackend
	afterWrite func()
	reads      int
}

func (b *bypassReadProbe) SaveBypassRules(ctx context.Context, original, value localproxy.BypassRules) error {
	err := b.bypassSaveBackend.SaveBypassRules(ctx, original, value)
	b.afterWrite()
	return err
}

func (b *bypassReadProbe) Snapshot(ctx context.Context) (app.Snapshot, error) {
	b.reads++
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > stateRefreshTimeout {
		return app.Snapshot{}, errors.New("missing read deadline")
	}
	if err := ctx.Err(); err != nil {
		return app.Snapshot{Generation: "partial"}, err
	}
	return b.bypassSaveBackend.Snapshot(ctx)
}

func TestSystemBypassReadAfterCommitSurvivesCancelButExplicitRetryCanStop(t *testing.T) {
	m, backend := bypassSaveModel(t)
	defer m.stopRuntime()
	b := &bypassReadProbe{bypassSaveBackend: backend}
	m.backend = b
	b.syncErr = errors.New("desktop unavailable")
	b.snapshot.Generation = "committed"
	action := actionCmd(t, m.portsActivate("ports.save"))
	b.afterWrite = m.cancel
	m, _ = update(m, action())
	if b.reads != 1 || m.snapshotStale || m.snapshot.Generation != "committed" || !m.ports.applied || m.ports.step != "result" {
		t.Fatal("cancel after the write obscured the saved preference or its fresh snapshot")
	}

	retry := actionCmd(t, m.portsActivate("bypass.refresh"))
	m.cancel()
	reply := retry().(portsMsg)
	if !errors.Is(reply.refreshError, context.Canceled) || reply.snapshot != nil {
		t.Fatal("explicit refresh ignored cancellation or retained a partial snapshot")
	}
	m, _ = update(m, reply)
	if !m.snapshotStale || m.snapshot.Generation != "committed" || !m.ports.applied || m.ports.bypassOriginal.SystemBypass != "new.test" {
		t.Fatal("cancelled refresh lost the receipt or published a partial snapshot")
	}
	m, _ = update(m, actionCmd(t, m.portsActivate("bypass.refresh"))())
	if m.snapshotStale || m.ports.open || b.reads != 3 || b.writes != 1 {
		t.Fatalf("retry repeated the write or did not restore current state: %d reads, %d writes", b.reads, b.writes)
	}
}

func TestLateSaveObservationCannotInvalidateCurrentState(t *testing.T) {
	m, _ := bypassSaveModel(t)
	defer m.stopRuntime()
	m.snapshot.Generation = "current"
	m.id++
	for _, outcome := range []saveOutcome{
		observedSave(true, app.Snapshot{Generation: "old"}, nil),
		observedSave(true, app.Snapshot{}, errors.New("previous read failed")),
	} {
		m.acceptPorts(portsMsg{id: m.id - 1, kind: "bypass", savedBypass: localproxy.BypassRules{SystemBypass: "stale.test"}, saveOutcome: outcome})
		if m.snapshotStale || m.snapshot.Generation != "current" || m.ports.bypassOriginal.SystemBypass != "old.test" {
			t.Fatal("late save affected the new editor")
		}
	}
}
