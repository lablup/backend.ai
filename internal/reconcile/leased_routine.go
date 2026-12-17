package reconcile

import (
	"context"
	"log/slog"
	"runtime/debug"

	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
)

// leasedRoutine runs job only while this server holds the lease of claim. Every server
// runs it: at once and a third of the TTL after each round, it holds the lease and
// matches the job to it. The job does not see the lease.
//
//   - The lease held and the job not running: the job starts.
//   - The lease not held and the job running: the job stops.
//   - The job returned or panicked while the lease is held: the round starts it again
//     under the same lease.
//   - When the context ends, the job stops and the lease is released.
//   - A panic of the job ends its run like a return. A panic in a round is logged and the
//     next round runs; Run returns only when the context ends.
type leasedRoutine struct {
	claim *leaseClaim
	job   routine.Routine
	// build makes the job of the lease just acquired, which job replaces when it is set. The
	// job it returns sees the lease it was built for, and a lease acquired again builds a new job.
	build func(worker.Lease) routine.Routine

	// active runs the job, nil when the job does not run.
	active *routine.Group
	// running is the job active runs.
	running routine.Routine
}

// Name names the routine by its lease.
func (r *leasedRoutine) Name() string { return "lease " + r.claim.name }

// Run holds the lease and runs the job until the context ends. It returns nil.
func (r *leasedRoutine) Run(ctx context.Context) error {
	defer r.stop(ctx)
	r.recoveredRound(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.jobDone():
			// The job returned or panicked under the held lease; the next round starts it again.
			slog.ErrorContext(ctx, "job returned while the lease is held", "lease", r.claim.name, "job", r.running.Name())
			r.stopJob(ctx)
		case <-r.claim.clock.After(r.claim.ttl / 3):
			r.recoveredRound(ctx)
		}
	}
}

// jobDone is closed when the running job returned. It is nil when no job runs.
func (r *leasedRoutine) jobDone() <-chan struct{} {
	if r.active == nil {
		return nil
	}
	return r.active.Done()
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
	held := r.claim.hold(ctx)
	switch {
	case held && r.active == nil:
		job := r.job
		if r.build != nil {
			job = r.build(*r.claim.held)
		}
		g, _ := routine.NewGroup(ctx)
		g.Go(job)
		r.active, r.running = g, job
	case !held && r.active != nil:
		r.stopJob(ctx)
	}
}

// stop stops the job and releases the lease.
func (r *leasedRoutine) stop(ctx context.Context) {
	r.stopJob(ctx)
	r.claim.release(ctx)
}

// stopJob stops the job and waits for it. It does nothing when the job does not run.
func (r *leasedRoutine) stopJob(ctx context.Context) {
	g := r.active
	if g == nil {
		return
	}
	r.active = nil
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.ErrorContext(ctx, "job failed", "lease", r.claim.name, "error", err)
	}
}
