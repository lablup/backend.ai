package reconcile

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
)

// stepSession runs one Step of a Machine while the lease of its type is held. Its scan
// routine finds the candidates of the Step and hands them in parts to its work routines, or
// applies them itself for an ordered Step; a target is never handled by two work routines of the Step at once. The wake-up outlives a
// run; begin gives each run of the lease job new parts and claims, so a claim a stopped run
// left does not hold a target back.
type stepSession struct {
	run      runner
	peers    *typeSessions
	opts     Options
	failures FailureStore
	clock    Clock

	wake chan struct{}
	jobs chan []entity.RuntimeID

	mu       sync.Mutex
	inflight map[entity.RuntimeID]struct{}
	dirty    map[entity.RuntimeID]struct{}
	// requested is when an Action asked for a target (Done or Applied), until which the
	// Action's Candidates leaves it out. It is memory of the run.
	requested map[entity.RuntimeID]time.Time
	// epoch is when the run began, from which the times of requested are aligned.
	epoch time.Time
	// touched are the targets that changed while they were being handled, so the handling may
	// have read them as before the change.
	touched map[entity.RuntimeID]struct{}
}

func newStepSession(r runner, peers *typeSessions, deps Deps) *stepSession {
	s := &stepSession{
		run:      r,
		peers:    peers,
		opts:     r.options(),
		failures: deps.Failures,
		clock:    deps.Clock,
		wake:     make(chan struct{}, 1),
	}
	s.begin()
	return s
}

// begin starts a run of the Step: new parts and no claim. Call it before the routines of the
// run start.
func (t *stepSession) begin() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.epoch = t.clock.Now()
	t.jobs = make(chan []entity.RuntimeID)
	t.inflight = make(map[entity.RuntimeID]struct{})
	t.dirty = make(map[entity.RuntimeID]struct{})
	t.requested = make(map[entity.RuntimeID]time.Time)
	t.touched = make(map[entity.RuntimeID]struct{})
}

// name names the Step: its entity type and phase.
func (t *stepSession) name() string { return string(t.run.entityType()) + " " + t.run.phase() }

// wakeUp asks the scan routine to scan now. Wake-ups that arrive while one is pending
// merge into it.
func (t *stepSession) wakeUp() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// touch makes an Action ask for id again at once: id changed outside the database. A target
// that is being handled is asked for once more after the handling. A Step has nothing to do.
func (t *stepSession) touch(id entity.RuntimeID) {
	if !t.run.isAction() {
		return
	}
	t.forget(id)
	t.wakeUp()
}

func (t *stepSession) forget(id entity.RuntimeID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.requested, id)
	if _, busy := t.inflight[id]; busy {
		t.touched[id] = struct{}{}
	}
}

// touchAll is touch for every target.
func (t *stepSession) touchAll() {
	if !t.run.isAction() {
		return
	}
	t.forgetAll()
	t.wakeUp()
}

func (t *stepSession) forgetAll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	clear(t.requested)
	for id := range t.inflight {
		t.touched[id] = struct{}{}
	}
}

// scanLoop is the scan routine of a stepSession. It scans at once, then after a wake-up,
// Options.PollInterval or the time a left out target comes back, and a further Options.ScanGap.
type scanLoop struct {
	t *stepSession
}

func (s scanLoop) Name() string { return "scan " + s.t.name() }

func (s scanLoop) Run(ctx context.Context) error {
	for {
		s.t.scan(ctx)
		if !s.t.waitScan(ctx) {
			return nil
		}
	}
}

// waitScan waits for the next scan and reports false when ctx ended.
func (t *stepSession) waitScan(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-t.wake:
	case <-t.clock.After(t.pollWait()):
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

// pollWait is the time to the next scan with no wake-up: Options.PollInterval, or less when a
// target the Action left out comes back sooner. A wait counted from the last scan would let a
// wake-up just before that time put the target off for one more interval.
func (t *stepSession) pollWait() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.clock.Now()
	wait := t.opts.PollInterval
	for _, until := range t.requested {
		wait = min(wait, until.Sub(now))
	}
	return max(wait, 0)
}

// skipped returns the targets an Action asked for within Options.PollInterval and forgets
// the ones whose time has passed. A Step has none.
func (t *stepSession) skipped() []entity.RuntimeID {
	if !t.run.isAction() {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.clock.Now()
	ids := make([]entity.RuntimeID, 0, len(t.requested))
	for id, until := range t.requested {
		if !now.Before(until) {
			delete(t.requested, id)
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// remember keeps ids as asked for until Options.PollInterval has passed, less up to
// Options.PollSlack: the times are rounded down to a multiple of it from the epoch, so the
// targets of one such time come back in one scan. The scans that follow cannot release more
// before the next time. A target touched during the handling is not kept.
func (t *stepSession) remember(ids []entity.RuntimeID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	after := t.clock.Now().Add(t.opts.PollInterval).Sub(t.epoch)
	until := t.epoch.Add(after.Truncate(t.opts.PollSlack))
	for _, id := range ids {
		if _, ok := t.touched[id]; !ok {
			t.requested[id] = until
		}
	}
}

func (t *stepSession) scan(ctx context.Context) {
	ids, err := t.run.candidates(ctx, t.skipped(), t.opts.Batch)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "scan candidates failed", "type", t.run.entityType(), "phase", t.run.phase(), "error", err)
		}
		return
	}
	var claimed []entity.RuntimeID
	for _, id := range ids {
		if t.claim(id) {
			claimed = append(claimed, id)
		}
	}
	if t.run.ordered() {
		// Applied here, so the next scan reads what this handling left and what arrived
		// during it, in one order. Wake-ups that arrive meanwhile merge into one.
		if len(claimed) > 0 {
			t.handle(ctx, claimed)
		}
		return
	}
	for _, part := range split(claimed, t.workers()) {
		select {
		case t.jobs <- part:
		case <-ctx.Done():
			return
		}
	}
}

// workers is the number of work routines of the Step: none for an ordered Step, whose scan
// routine applies each scan itself.
func (t *stepSession) workers() int {
	if t.run.ordered() {
		return 0
	}
	return t.opts.Workers
}

// split splits ids into at most n parts, in order, whose sizes differ by at most one.
func split(ids []entity.RuntimeID, n int) [][]entity.RuntimeID {
	n = min(n, len(ids))
	parts := make([][]entity.RuntimeID, 0, n)
	start := 0
	for i := range n {
		size := len(ids) / n
		if i < len(ids)%n {
			size++
		}
		parts = append(parts, ids[start:start+size])
		start += size
	}
	return parts
}

// claim marks id as being handled. When it already is, claim marks it dirty and returns
// false.
func (t *stepSession) claim(id entity.RuntimeID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, busy := t.inflight[id]; busy {
		t.dirty[id] = struct{}{}
		return false
	}
	t.inflight[id] = struct{}{}
	return true
}

// finish ends the handling of id and reports whether a scan found it or it was touched during
// the handling.
func (t *stepSession) finish(id entity.RuntimeID) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, found := t.dirty[id]
	_, changed := t.touched[id]
	delete(t.dirty, id)
	delete(t.touched, id)
	delete(t.inflight, id)
	return found || changed
}

// workLoop is a work routine of a stepSession.
type workLoop struct{ t *stepSession }

func (w workLoop) Name() string { return "work " + w.t.name() }

func (w workLoop) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case ids := <-w.t.jobs:
			w.t.handle(ctx, ids)
		}
	}
}

// handle applies the Step to ids. When a row moved (Done) it wakes every Step of the type,
// so the next Step runs without waiting for the poll. When an Action asked for targets it
// wakes its own scan, which finds the targets beyond the limit of the last one. When a scan
// found one of ids or one of them was touched during the handling it wakes this Step.
func (t *stepSession) handle(ctx context.Context, ids []entity.RuntimeID) {
	moved, requested := t.once(ctx, ids)
	woken := false
	for _, id := range ids {
		if t.finish(id) {
			woken = true
		}
	}
	switch {
	case moved:
		t.peers.wakeUp()
	case requested, woken:
		t.wakeUp()
	}
}

// once applies the Step to ids, records the failures of the Steps that did not
// commit and reports whether a row moved and whether an Action asked for a target.
func (t *stepSession) once(ctx context.Context, ids []entity.RuntimeID) (moved, requested bool) {
	res, err := t.run.step(ctx, ids)
	if ctx.Err() != nil {
		return false, false
	}
	if err != nil {
		slog.WarnContext(ctx, "reconcile failed", "type", t.run.entityType(), "phase", t.run.phase(), "targets", len(ids), "error", err)
		return false, false
	}
	t.remember(res.requested)
	if len(res.failures) > 0 {
		t.record(ctx, res.failures)
	}
	return len(res.moved) > 0, len(res.requested) > 0
}

func (t *stepSession) record(ctx context.Context, rs []worker.FailureRecord) {
	defer func() {
		if v := recover(); v != nil {
			slog.ErrorContext(ctx, "record failures panicked", "type", t.run.entityType(), "phase", t.run.phase(), "targets", len(rs), "panic", v)
		}
	}()
	if err := t.failures.RecordFailures(ctx, rs); err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "record failures failed", "type", t.run.entityType(), "phase", t.run.phase(), "targets", len(rs), "error", err)
	}
}

// typeSessions are the Step sessions of one entity type. A wake-up of the type wakes each.
type typeSessions struct {
	all []*stepSession
}

func (t *typeSessions) wakeUp() {
	for _, s := range t.all {
		s.wakeUp()
	}
}
