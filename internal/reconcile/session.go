package reconcile

import (
	"context"
	"log/slog"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// typeSession runs one Machine while the lease is held. Its scan routine finds the
// candidates and hands them to its work routines; a target is never handled by two work
// routines at once.
type typeSession struct {
	run      runner
	opts     Options
	failures FailureStore
	clock    Clock

	wake chan struct{}
	jobs chan entity.RuntimeID

	mu       sync.Mutex
	inflight map[entity.RuntimeID]struct{}
	dirty    map[entity.RuntimeID]struct{}
}

func newTypeSession(r runner, deps Deps) *typeSession {
	return &typeSession{
		run:      r,
		opts:     r.options(),
		failures: deps.Failures,
		clock:    deps.Clock,
		wake:     make(chan struct{}, 1),
		jobs:     make(chan entity.RuntimeID),
		inflight: make(map[entity.RuntimeID]struct{}),
		dirty:    make(map[entity.RuntimeID]struct{}),
	}
}

// wakeUp asks the scan routine to scan now. Wake-ups that arrive while one is pending
// merge into it.
func (t *typeSession) wakeUp() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// scanLoop is the scan routine of a typeSession. It scans once ready is closed, then after a
// wake-up or Options.PollInterval and a further Options.ScanGap.
type scanLoop struct {
	t     *typeSession
	ready <-chan struct{}
}

func (s scanLoop) Name() string { return "scan " + string(s.t.run.entityType()) }

func (s scanLoop) Run(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return nil
	case <-s.ready:
	}
	for {
		s.t.scan(ctx)
		if !s.t.waitScan(ctx) {
			return nil
		}
	}
}

// waitScan waits for the next scan and reports false when ctx ended.
func (t *typeSession) waitScan(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-t.wake:
	case <-t.clock.After(t.opts.PollInterval):
	}
	select {
	case <-ctx.Done():
		return false
	case <-t.clock.After(t.opts.ScanGap):
	}
	// The scan that follows covers the wake-ups that arrived during the gap.
	select {
	case <-t.wake:
	default:
	}
	return true
}

func (t *typeSession) scan(ctx context.Context) {
	ids, err := t.run.candidates(ctx, t.opts.Batch)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "scan candidates failed", "type", t.run.entityType(), "error", err)
		}
		return
	}
	for _, id := range ids {
		if !t.claim(id) {
			continue
		}
		select {
		case t.jobs <- id:
		case <-ctx.Done():
			return
		}
	}
}

// claim marks id as being handled. When it already is, claim marks it dirty and returns
// false.
func (t *typeSession) claim(id entity.RuntimeID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, busy := t.inflight[id]; busy {
		t.dirty[id] = struct{}{}
		return false
	}
	t.inflight[id] = struct{}{}
	return true
}

// finish ends the handling of id and reports whether a scan found it during the handling.
func (t *typeSession) finish(id entity.RuntimeID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, woken := t.dirty[id]
	delete(t.dirty, id)
	delete(t.inflight, id)
	return woken
}

// workLoop is a work routine of a typeSession.
type workLoop struct{ t *typeSession }

func (w workLoop) Name() string { return "work " + string(w.t.run.entityType()) }

func (w workLoop) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case id := <-w.t.jobs:
			w.t.handle(ctx, id)
		}
	}
}

// handle applies one Step to id. It wakes the scan when the Step finished (Done), so the
// next Step runs without waiting for the poll, or when a scan found id during the handling.
func (t *typeSession) handle(ctx context.Context, id entity.RuntimeID) {
	moved := t.once(ctx, id)
	if woken := t.finish(id); moved || woken {
		t.wakeUp()
	}
}

// once applies one Step to id, records a Retry and reports whether the row moved.
func (t *typeSession) once(ctx context.Context, id entity.RuntimeID) bool {
	res, applied, err := t.run.step(ctx, id)
	if ctx.Err() != nil {
		return false
	}
	if err != nil {
		slog.WarnContext(ctx, "reconcile failed", "type", id.Type, "id", id.UUID, "error", err)
		return false
	}
	switch res.Kind {
	case Done:
		return applied
	case Stale:
		// The writer that moved the row notifies.
		return false
	case Retry:
		t.record(ctx, worker.FailureRecord{Target: id, Failure: res.Failure})
	}
	return false
}

func (t *typeSession) record(ctx context.Context, r worker.FailureRecord) {
	defer func() {
		if v := recover(); v != nil {
			slog.ErrorContext(ctx, "record failure panicked", "type", r.Target.Type, "id", r.Target.UUID, "panic", v)
		}
	}()
	if err := t.failures.RecordFailure(ctx, r); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "record failure failed", "type", r.Target.Type, "id", r.Target.UUID, "error", err)
	}
}
