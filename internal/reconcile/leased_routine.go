package reconcile

import (
	"context"
	"log/slog"
	"runtime/debug"

	"github.com/lablup/backend.ai/internal/routine"
)

// leasedRoutine runs job only while this server holds the lease of claim. Every server
// runs it: at once and a third of the TTL after each round, it holds the lease and
// matches the job to it. The job does not see the lease.
//
//   - The lease held and the job not running: the job starts.
//   - The lease not held and the job running: the job stops.
//   - The job returned while the lease is held: the job stops, the lease is released and
//     the same round holds the lease again.
//   - When the context ends, the job stops and the lease is released.
//   - A panic of the job ends its run like a return. A panic in a round is logged and the
//     next round runs; Run returns only when the context ends.
type leasedRoutine struct {
	claim *leaseClaim
	job   routine.Routine
	clock Clock

	// active runs the job, nil when the job does not run.
	active *routine.Group
}

// Name names the routine by its lease.
func (r *leasedRoutine) Name() string { return "lease " + r.claim.name }

// Run holds the lease and runs the job until the context ends. It returns nil.
func (r *leasedRoutine) Run(ctx context.Context) error {
	defer r.stop(ctx)
	for {
		r.recoveredRound(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-r.clock.After(r.claim.ttl / 3):
		}
	}
}

// recoveredRound runs a round and logs its panic.
func (r *leasedRoutine) recoveredRound(ctx context.Context) {
	defer func() {
		if v := recover(); v != nil {
			slog.ErrorContext(ctx, "lease round panicked", "lease", r.claim.name, "panic", v, "stack", string(debug.Stack()))
		}
	}()
	r.round(ctx)
}

func (r *leasedRoutine) round(ctx context.Context) {
	if r.active != nil && !r.active.Running() {
		slog.ErrorContext(ctx, "job returned while the lease is held", "lease", r.claim.name, "job", r.job.Name())
		r.stop(ctx)
	}
	held := r.claim.hold(ctx)
	switch {
	case held && r.active == nil:
		g, _ := routine.NewGroup(ctx)
		g.Go(r.job)
		r.active = g
	case !held && r.active != nil:
		r.stop(ctx)
	}
}

// stop stops the job and waits for it, then releases the lease when it is still held.
func (r *leasedRoutine) stop(ctx context.Context) {
	if g := r.active; g != nil {
		r.active = nil
		g.Stop()
		if err := g.Wait(); err != nil {
			slog.ErrorContext(ctx, "job failed", "lease", r.claim.name, "error", err)
		}
	}
	r.claim.release(ctx)
}
