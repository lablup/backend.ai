package environment

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
)

// retryBackoff is the wait before a routine that returned runs again: base, doubled after each
// return up to limit. A run longer than limit starts the count again.
type retryBackoff struct{ base, limit time.Duration }

// follower runs one routine of an Environment at a time, and that of the Environment which
// replaces it. Only one goroutine uses it.
type follower struct {
	// routine returns the routine of env, false for one that has none.
	routine func(env Environment) (routine.Routine, bool)
	clock   reconcile.Clock
	retry   retryBackoff

	env     Environment
	g       *routine.Group
	started time.Time
	// wait is the last wait, and retryAt its end, zero while no routine has returned.
	wait    time.Duration
	retryAt time.Time
	// logged is the last failure logged: the same one is not logged again.
	logged string
}

// follow runs the routine of env when it is not the one running, and stops the one of the
// environment it replaces without waiting for it: it returns that group, nil when none ran. A
// routine that returned runs again after the backoff.
func (f *follower) follow(ctx context.Context, env Environment) (replaced *routine.Group) {
	if f.env != env {
		replaced = f.cancel()
		f.env, f.wait, f.retryAt, f.logged = env, 0, time.Time{}, ""
	} else if f.g != nil {
		select {
		case <-f.g.Done():
			f.returned(ctx)
		default:
			return nil
		}
	}
	if f.clock.Now().Before(f.retryAt) {
		return replaced
	}
	r, ok := f.routine(env)
	if !ok {
		return replaced
	}
	g, _ := routine.NewGroup(ctx)
	g.Go(r)
	f.g, f.started = g, f.clock.Now()
	return replaced
}

// returned takes the failure of the routine that returned and sets the time to run it again.
func (f *follower) returned(ctx context.Context) {
	now := f.clock.Now()
	if now.Sub(f.started) > f.retry.limit {
		f.wait, f.logged = 0, ""
	}
	if err := f.g.Wait(); err != nil {
		if msg := fmt.Sprint(err); msg != f.logged {
			f.logged = msg
			slog.WarnContext(ctx, "the routine of an execution environment failed; it runs again with a backoff", "error", err)
		}
	}
	f.g = nil
	f.wait = min(max(2*f.wait, f.retry.base), f.retry.limit)
	f.retryAt = now.Add(f.wait)
}

// cancel ends the context of the running routine and returns its group, nil when none runs.
func (f *follower) cancel() *routine.Group {
	g := f.g
	f.env, f.g = nil, nil
	if g != nil {
		g.Stop()
	}
	return g
}

// stop ends the routine and waits for it.
func (f *follower) stop(ctx context.Context) {
	if g := f.cancel(); g != nil {
		if err := g.Wait(); err != nil {
			slog.WarnContext(ctx, "the routine of an execution environment failed", "error", err)
		}
	}
}

// maintenanceOf is the routine of a Maintainer.
func maintenanceOf(env Environment) (routine.Routine, bool) {
	m, ok := env.(Maintainer)
	if !ok {
		return nil, false
	}
	return m.Maintenance(), true
}
