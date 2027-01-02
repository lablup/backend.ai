package environment

import (
	"context"
	"log/slog"

	"github.com/lablup/backend.ai/internal/routine"
)

// follower runs one routine of an Environment at a time, and that of the Environment which
// replaces it.
type follower struct {
	// routine returns the routine of env, false for one that has none.
	routine func(env Environment) (routine.Routine, bool)
	env     Environment
	g       *routine.Group
}

// follow runs the routine of env when it is not the one running, and stops the one of the
// environment it replaces.
func (f *follower) follow(ctx context.Context, env Environment) {
	if f.env == env {
		select {
		case <-f.g.Done():
			// The routine returned: start it again at the next call.
		default:
			return
		}
	}
	f.stop(ctx)
	r, ok := f.routine(env)
	if !ok {
		return
	}
	g, _ := routine.NewGroup(ctx)
	g.Go(r)
	f.env, f.g = env, g
}

func (f *follower) stop(ctx context.Context) {
	g := f.g
	f.env, f.g = nil, nil
	if g == nil {
		return
	}
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.WarnContext(ctx, "the routine of an execution environment failed", "error", err)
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
