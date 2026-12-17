package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
)

// LeasedSet is a set of jobs that run under a lease each, where the leases are not known when
// the Worker is built, such as one lease per registered execution environment. Every Interval
// the Worker asks Names which leases should exist now. For each name it holds or tries to hold
// that lease as a registered routine does, and while it holds the lease it runs the job Job
// builds for the lease it acquired. A name that Names no longer lists is stopped and its lease
// released.
type LeasedSet struct {
	// Name names the set in the logs.
	Name string
	// Interval is the time between two calls of Names.
	Interval time.Duration
	// Names lists the lease names that should run now. A name is the name of a lease in the
	// `leases` table: it differs from the entity types of the Machines, the names of the
	// routines and the names of the other sets.
	Names func(ctx context.Context) ([]string, error)
	// Job builds the job of an acquired lease. The job sees the lease, so it can condition its
	// writes on the term; a lease acquired again builds a new job.
	Job func(worker.Lease) routine.Routine
}

func (s LeasedSet) validate() error {
	switch {
	case s.Name == "":
		return errors.New("the name must not be empty")
	case s.Interval <= 0:
		return fmt.Errorf("the interval must be positive: %s", s.Interval)
	case s.Names == nil || s.Job == nil:
		return errors.New("names and job are required")
	}
	return nil
}

// RegisterLeasedSet adds set. Call it before Run, not at the same time. It returns an error when
// Run has started, when the set is invalid or when its name is the name of another set.
func (w *Worker) RegisterLeasedSet(set LeasedSet) error {
	if w.started.Load() {
		return fmt.Errorf("register leased set %q: the worker is running", set.Name)
	}
	if err := set.validate(); err != nil {
		return fmt.Errorf("register leased set %q: %w", set.Name, err)
	}
	for _, s := range w.sets {
		if s.Name == set.Name {
			return fmt.Errorf("duplicate leased set %q", set.Name)
		}
	}
	w.sets = append(w.sets, set)
	return nil
}

// leasedSetRoutine keeps one leasedRoutine for each name of the set.
type leasedSetRoutine struct {
	set   LeasedSet
	w     *Worker
	items map[string]*routine.Group
}

func (r *leasedSetRoutine) Name() string { return "leased set " + r.set.Name }

// Run matches the leased routines to the names every interval until the context ends. It
// returns nil.
func (r *leasedSetRoutine) Run(ctx context.Context) error {
	r.items = map[string]*routine.Group{}
	defer r.stopAll(ctx)
	for {
		r.recoveredSync(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-r.w.deps.Clock.After(r.set.Interval):
		}
	}
}

// recoveredSync runs a sync and logs its panic.
func (r *leasedSetRoutine) recoveredSync(ctx context.Context) {
	defer func() {
		if v := recover(); v != nil {
			slog.ErrorContext(ctx, "leased set sync panicked", "set", r.set.Name, "panic", v)
		}
	}()
	r.sync(ctx)
}

func (r *leasedSetRoutine) sync(ctx context.Context) {
	names, err := r.set.Names(ctx)
	if err != nil {
		slog.WarnContext(ctx, "list the leases of the set failed", "set", r.set.Name, "error", err)
		return
	}
	want := make(map[string]struct{}, len(names))
	for _, n := range names {
		want[n] = struct{}{}
	}
	for n, g := range r.items {
		_, listed := want[n]
		select {
		case <-g.Done():
			slog.ErrorContext(ctx, "leased routine returned", "set", r.set.Name, "lease", n)
			r.stop(ctx, n)
		default:
			if !listed {
				r.stop(ctx, n)
			}
		}
	}
	for _, n := range names {
		if _, ok := r.items[n]; ok || r.w.reserved(n) {
			if !ok {
				slog.ErrorContext(ctx, "the lease name of the set is a reserved name", "set", r.set.Name, "lease", n)
			}
			continue
		}
		g, _ := routine.NewGroup(ctx)
		g.Go(&leasedRoutine{claim: r.w.claim(n), build: r.set.Job})
		r.items[n] = g
	}
}

// stop stops the leased routine of name and waits for it; the lease is released.
func (r *leasedSetRoutine) stop(ctx context.Context, name string) {
	g := r.items[name]
	delete(r.items, name)
	g.Stop()
	if err := g.Wait(); err != nil {
		slog.ErrorContext(ctx, "leased routine failed", "set", r.set.Name, "lease", name, "error", err)
	}
}

func (r *leasedSetRoutine) stopAll(ctx context.Context) {
	for n := range r.items {
		r.stop(ctx, n)
	}
}

// reserved reports whether name is the name of a Machine type or of a registered routine.
func (w *Worker) reserved(name string) bool {
	for _, t := range w.types {
		if string(t.t) == name {
			return true
		}
	}
	for _, j := range w.jobs {
		if j.name == name {
			return true
		}
	}
	return false
}
