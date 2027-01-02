package environment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/routine"
)

// WatchesOptions tunes Watches.
type WatchesOptions struct {
	// Interval is the time between two matches of the running watches to the registry.
	Interval time.Duration
	// RetryBase is the wait before a watch that failed runs again. It doubles after each failure
	// up to RetryMax.
	RetryBase, RetryMax time.Duration
	// StopTimeout is how long Run waits for the watches to end once its context ends.
	StopTimeout time.Duration
}

// Validate checks the options. Every time must be positive and RetryMax at least RetryBase.
func (o WatchesOptions) Validate() error {
	if o.Interval <= 0 || o.RetryBase <= 0 || o.StopTimeout <= 0 {
		return fmt.Errorf("environment watch interval, retry base and stop timeout must be positive: %s, %s, %s", o.Interval, o.RetryBase, o.StopTimeout)
	}
	if o.RetryMax < o.RetryBase {
		return fmt.Errorf("environment watch retry maximum %s is below the base %s", o.RetryMax, o.RetryBase)
	}
	return nil
}

// Watches is the routine that runs the Routine of each registered Watcher on this server,
// whoever holds the lease of the environment, so that every server can answer from its own
// cache. Build it with NewWatches.
type Watches struct {
	reg   *Registry
	sink  ChangeSink
	clock reconcile.Clock
	opts  WatchesOptions
}

// NewWatches returns the Watches of the registry. It matches the running routines to the
// registry every interval: a new environment starts, a replaced one starts again and a removed
// one stops, none waiting for another. sink receives the change hints of the environments whose
// Watcher is a ChangeSource.
func NewWatches(reg *Registry, sink ChangeSink, clock reconcile.Clock, opts WatchesOptions) (*Watches, error) {
	if reg == nil || sink == nil || clock == nil {
		return nil, errors.New("environment watches: registry, sink and clock are required")
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	return &Watches{reg: reg, sink: sink, clock: clock, opts: opts}, nil
}

// Name names the routine.
func (*Watches) Name() string { return "environment watches" }

// running are the watches of one run: those of the registered environments, and those told to
// stop that have not returned.
type running struct {
	followers map[entity.ExecutionEnvironmentID]*follower
	stopping  []*routine.Group
}

// Run runs the watches until ctx ends, and then stops them all, waiting at most
// WatchesOptions.StopTimeout. It returns nil.
func (w *Watches) Run(ctx context.Context) error {
	r := &running{followers: map[entity.ExecutionEnvironmentID]*follower{}}
	defer w.stop(ctx, r)
	for {
		w.match(ctx, r)
		select {
		case <-ctx.Done():
			return nil
		case <-w.clock.After(w.opts.Interval):
		}
	}
}

// match makes the running watches those of the registered environments.
func (w *Watches) match(ctx context.Context, r *running) {
	r.stopping = slices.DeleteFunc(r.stopping, returned)
	listed := map[entity.ExecutionEnvironmentID]bool{}
	for _, id := range w.reg.IDs() {
		found, ok := w.reg.Lookup(id)
		if !ok {
			continue
		}
		listed[id] = true
		f := r.followers[id]
		if f == nil {
			f = &follower{routine: w.watchOf(id), clock: w.clock, retry: retryBackoff{base: w.opts.RetryBase, limit: w.opts.RetryMax}}
			r.followers[id] = f
		}
		if g := f.follow(ctx, found.Env); g != nil {
			r.stopping = append(r.stopping, g)
		}
	}
	for id, f := range r.followers {
		if listed[id] {
			continue
		}
		if g := f.cancel(); g != nil {
			r.stopping = append(r.stopping, g)
		}
		delete(r.followers, id)
	}
}

// returned reports whether every routine of the group returned.
func returned(g *routine.Group) bool {
	select {
	case <-g.Done():
		return true
	default:
		return false
	}
}

// stop ends every watch and waits for them, at most StopTimeout.
func (w *Watches) stop(ctx context.Context, r *running) {
	for _, f := range r.followers {
		if g := f.cancel(); g != nil {
			r.stopping = append(r.stopping, g)
		}
	}
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.opts.StopTimeout)
	defer cancel()
	for _, g := range r.stopping {
		if err := g.WaitContext(bounded); err != nil {
			slog.WarnContext(ctx, "a watch of an execution environment did not end cleanly", "error", err)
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
