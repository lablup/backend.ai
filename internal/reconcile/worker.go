package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
)

// Worker runs the registered Machines. Each entity type runs under the lease named by the
// type, on the one server that holds it, so the types spread over the servers. It is a
// routine.Routine that every server runs.
type Worker struct {
	cfg     Config
	deps    Deps
	types   []typeRunners
	jobs    []leasedJob
	sets    []LeasedSet
	wakers  map[entity.Type][]Waker
	slots   atomic.Int64
	started atomic.Bool
	// sessions are the Step sessions of Run, which Touch reaches.
	sessions atomic.Pointer[map[entity.Type]*typeSessions]
}

// typeRunners are the runners of the Steps of the Machine of one entity type, and the routines
// registered under the lease of the type.
type typeRunners struct {
	t       entity.Type
	runners []runner
	jobs    []routine.Routine
}

// leasedJob is a routine registered with RegisterRoutine under the lease name.
type leasedJob struct {
	name string
	job  routine.Routine
}

// NewWorker returns the Worker with no Machine; Register adds them. It returns an error for
// an empty holder, a lease TTL that is not positive, a negative acquire delay or a missing
// Deps field.
func NewWorker(cfg Config, deps Deps) (*Worker, error) {
	switch {
	case cfg.Holder == "":
		return nil, errors.New("holder must not be empty")
	case cfg.LeaseTTL <= 0:
		return nil, fmt.Errorf("lease ttl must be positive: %s", cfg.LeaseTTL)
	case cfg.AcquireDelay < 0:
		return nil, fmt.Errorf("acquire delay must not be negative: %s", cfg.AcquireDelay)
	case deps.Leases == nil || deps.Notifications == nil || deps.Failures == nil || deps.Clock == nil:
		return nil, errors.New("leases, notifications, failures and clock must be set")
	}
	return &Worker{cfg: cfg, deps: deps}, nil
}

// Waker is work with no Machine that a notification of an entity type wakes. Wake returns at
// once, also while the work does not run.
type Waker interface{ Wake() }

// RegisterWake makes each notification of the entity type t, and each Connected notification,
// call k.Wake, so a routine does not wait for its poll. Call it before Run, not at the same
// time. It returns an error when Run has started, when t is empty or k is nil.
func (w *Worker) RegisterWake(t entity.Type, k Waker) error {
	switch {
	case w.started.Load():
		return fmt.Errorf("register wake %q: the worker is running", t)
	case t == "":
		return errors.New("register wake: the entity type must not be empty")
	case k == nil:
		return fmt.Errorf("register wake %q: the waker is nil", t)
	}
	if w.wakers == nil {
		w.wakers = map[entity.Type][]Waker{}
	}
	w.wakers[t] = append(w.wakers[t], k)
	return nil
}

// RegisterRoutine adds job, which runs only on the server that holds the lease name, as the
// Machine of an entity type does; the lease is acquired, renewed and released the same way.
// Use it for work with no Machine, such as a periodic job. job returns when its context
// ends, and a return or a panic before that is logged and the next check starts it again.
// Call it before Run, not at the same time. It returns an error when Run has started, when
// the name is empty or the job is nil, or when the name is the name of another job or the
// type of a registered Machine.
func (w *Worker) RegisterRoutine(name string, job routine.Routine) error {
	switch {
	case w.started.Load():
		return fmt.Errorf("register routine %q: the worker is running", name)
	case name == "":
		return errors.New("register routine: the name must not be empty")
	case job == nil:
		return fmt.Errorf("register routine %q: the job is nil", name)
	}
	for _, t := range w.types {
		if string(t.t) == name {
			return fmt.Errorf("register routine %q: the name is a registered entity type", name)
		}
	}
	for _, j := range w.jobs {
		if j.name == name {
			return fmt.Errorf("duplicate routine %q", name)
		}
	}
	w.jobs = append(w.jobs, leasedJob{name: name, job: job})
	return nil
}

// RegisterTypeRoutine adds job to the lease of the entity type t: it runs with the Machine of
// t on the server that holds that lease, and returns when its context ends. Use it for periodic
// work that belongs to the entity type. Call it after Register of t and before Run. It returns an
// error when Run has started, when t has no Machine or the job is nil.
func (w *Worker) RegisterTypeRoutine(t entity.Type, job routine.Routine) error {
	switch {
	case w.started.Load():
		return fmt.Errorf("register type routine %q: the worker is running", t)
	case job == nil:
		return fmt.Errorf("register type routine %q: the job is nil", t)
	}
	for i := range w.types {
		if w.types[i].t == t {
			w.types[i].jobs = append(w.types[i].jobs, job)
			return nil
		}
	}
	return fmt.Errorf("register type routine %q: no Machine of the type is registered", t)
}

// Types returns the entity types whose Machine is registered, in the order of Register.
func (w *Worker) Types() []entity.Type {
	out := make([]entity.Type, 0, len(w.types))
	for _, t := range w.types {
		out = append(out, t.t)
	}
	return out
}

// Routines returns the names of the routines registered with RegisterRoutine, in the order of
// registration.
func (w *Worker) Routines() []string {
	out := make([]string, 0, len(w.jobs))
	for _, j := range w.jobs {
		out = append(out, j.name)
	}
	return out
}

// Name names the routine of the Worker.
func (w *Worker) Name() string { return "reconcile" }

// Run runs, for each entity type, the Steps of its Machine while this server holds the lease
// of the type, and the dispatcher of the wake-ups, until ctx ends. It returns nil.
func (w *Worker) Run(ctx context.Context) error {
	w.started.Store(true)
	g, _ := routine.NewGroup(ctx)
	sessions := make(map[entity.Type]*typeSessions, len(w.types))
	for _, tr := range w.types {
		ts := &typeSessions{}
		for _, r := range tr.runners {
			ts.all = append(ts.all, newStepSession(r, ts, w.deps))
		}
		sessions[tr.t] = ts
		g.Go(&leasedRoutine{claim: w.claim(string(tr.t)), job: typeJob{t: tr.t, sessions: ts, jobs: tr.jobs}})
	}
	w.sessions.Store(&sessions)
	for _, j := range w.jobs {
		g.Go(&leasedRoutine{claim: w.claim(j.name), job: j.job})
	}
	for _, set := range w.sets {
		g.Go(&leasedSetRoutine{set: set, w: w})
	}
	g.Go(dispatcher{notes: w.deps.Notifications, sessions: sessions, wakers: w.wakers})
	return g.Wait()
}

func (w *Worker) claim(name string) *leaseClaim {
	return &leaseClaim{
		name: name, holder: w.cfg.Holder, ttl: w.cfg.LeaseTTL,
		leases: w.deps.Leases, clock: w.deps.Clock, slots: &w.slots, delay: w.cfg.AcquireDelay,
	}
}

// typeJob runs the Steps of one entity type: a scan routine and Options.Workers work
// routines (none for an ordered Step) for each, and the routines of the type. It is the job of the lease of the type.
type typeJob struct {
	t        entity.Type
	sessions *typeSessions
	jobs     []routine.Routine
}

func (j typeJob) Name() string { return "machine " + string(j.t) }

func (j typeJob) Run(ctx context.Context) error {
	for _, s := range j.sessions.all {
		s.begin()
	}
	g, _ := routine.NewGroup(ctx)
	for _, s := range j.sessions.all {
		g.Go(scanLoop{t: s})
		for range s.workers() {
			g.Go(workLoop{t: s})
		}
	}
	for _, job := range j.jobs {
		g.Go(job)
	}
	return g.Wait()
}

// dispatcher turns the notifications into wake-ups of the Steps and the Wakers of a type. A
// Connected notification wakes every one. It runs whether or not the leases are held; a wake-up of
// a Step that does not run waits for its next run.
type dispatcher struct {
	notes    <-chan worker.Notification
	sessions map[entity.Type]*typeSessions
	wakers   map[entity.Type][]Waker
}

func (d dispatcher) Name() string { return "dispatch" }

// Run wakes the Steps and the Wakers until ctx ends. When the channel closes it stops waking them,
// and the scans run on the poll.
func (d dispatcher) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case n, ok := <-d.notes:
			if !ok {
				slog.WarnContext(ctx, "the wake-up notifications closed; the scans run on the poll")
				return nil
			}
			d.wake(n)
		}
	}
}

func (d dispatcher) wake(n worker.Notification) {
	if n.Connected {
		d.wakeAll()
		return
	}
	if ts, ok := d.sessions[n.Type]; ok {
		ts.wakeUp()
	}
	for _, k := range d.wakers[n.Type] {
		k.Wake()
	}
}

func (d dispatcher) wakeAll() {
	for _, ts := range d.sessions {
		ts.wakeUp()
	}
	for _, ks := range d.wakers {
		for _, k := range ks {
			k.Wake()
		}
	}
}
