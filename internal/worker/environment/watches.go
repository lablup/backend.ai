package environment

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
)

// Watches is the routine that runs the Routine of each registered Watcher on this server,
// whoever holds the lease of the environment, so that every server can answer from its own
// cache. Build it with NewWatches.
type Watches struct {
	reg      *Registry
	sink     ChangeSink
	clock    reconcile.Clock
	interval time.Duration
}

// NewWatches returns the Watches of the registry. It matches the running routines to the
// registry every interval: a new environment starts, a replaced one starts again and a removed
// one stops. sink receives the change hints of the environments whose Watcher is a ChangeSource.
func NewWatches(reg *Registry, sink ChangeSink, clock reconcile.Clock, interval time.Duration) (*Watches, error) {
	if reg == nil || sink == nil || clock == nil {
		return nil, errors.New("environment watches: registry, sink and clock are required")
	}
	if interval <= 0 {
		return nil, fmt.Errorf("environment watch interval must be positive: %s", interval)
	}
	return &Watches{reg: reg, sink: sink, clock: clock, interval: interval}, nil
}

// Name names the routine.
func (*Watches) Name() string { return "environment watches" }

// Run runs the watches until ctx ends, and then stops them all. It returns nil.
func (w *Watches) Run(ctx context.Context) error {
	running := map[entity.ExecutionEnvironmentID]*follower{}
	defer func() {
		for _, f := range running {
			f.stop(ctx)
		}
	}()
	for {
		w.match(ctx, running)
		select {
		case <-ctx.Done():
			return nil
		case <-w.clock.After(w.interval):
		}
	}
}

// match makes the running watches those of the registered environments.
func (w *Watches) match(ctx context.Context, running map[entity.ExecutionEnvironmentID]*follower) {
	listed := map[entity.ExecutionEnvironmentID]bool{}
	for _, id := range w.reg.IDs() {
		found, ok := w.reg.Lookup(id)
		if !ok {
			continue
		}
		listed[id] = true
		f := running[id]
		if f == nil {
			f = &follower{routine: w.watchOf(id)}
			running[id] = f
		}
		f.follow(ctx, found.Env)
	}
	for id, f := range running {
		if !listed[id] {
			f.stop(ctx)
			delete(running, id)
		}
	}
}

// watchOf is the routine of the Watcher of the environment id, with its changes passed on.
func (w *Watches) watchOf(id entity.ExecutionEnvironmentID) func(Environment) (routine.Routine, bool) {
	return func(env Environment) (routine.Routine, bool) {
		wr, ok := env.(Watcher)
		if !ok {
			return nil, false
		}
		listen(env, id, w.sink)
		return wr.Routine(), true
	}
}
