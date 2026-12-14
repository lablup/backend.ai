package reconcile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/worker"
	"github.com/lablup/backend.ai/internal/routine"
)

// GlobalLease is the name of the lease the Machines that use only the DB run under.
const GlobalLease = "global"

// Worker runs the registered Machines on the one server that holds the lease `global`.
// It is a routine.Routine that every server runs.
type Worker struct {
	job     *machines
	lease   *leasedRoutine
	started atomic.Bool
}

// NewWorker returns the Worker with no Machine; Register adds them. It returns an error for
// an empty holder, a lease TTL or a listen retry that is not positive, or a missing Deps
// field.
func NewWorker(cfg Config, deps Deps) (*Worker, error) {
	switch {
	case cfg.Holder == "":
		return nil, errors.New("holder must not be empty")
	case cfg.LeaseTTL <= 0:
		return nil, fmt.Errorf("lease ttl must be positive: %s", cfg.LeaseTTL)
	case cfg.ListenRetry <= 0:
		return nil, fmt.Errorf("listen retry must be positive: %s", cfg.ListenRetry)
	case deps.Leases == nil || deps.Listener == nil || deps.Failures == nil || deps.Clock == nil:
		return nil, errors.New("leases, listener, failures and clock must be set")
	}
	job := &machines{deps: deps, listenRetry: cfg.ListenRetry}
	claim := &leaseClaim{name: GlobalLease, holder: cfg.Holder, ttl: cfg.LeaseTTL, leases: deps.Leases, clock: deps.Clock}
	return &Worker{job: job, lease: &leasedRoutine{claim: claim, job: job}}, nil
}

// Name names the routine of the Worker.
func (w *Worker) Name() string { return "reconcile" }

// Run runs the Machines while this server holds the lease, until ctx ends. It returns nil.
func (w *Worker) Run(ctx context.Context) error {
	w.started.Store(true)
	return w.lease.Run(ctx)
}

// machines runs the registered Machines: a scan routine and Options.Workers work routines
// for each, and one dispatcher. It is the job of the lease.
type machines struct {
	deps        Deps
	listenRetry time.Duration
	all         []runner
}

func (m *machines) Name() string { return "machines" }

func (m *machines) Run(ctx context.Context) error {
	g, _ := routine.NewGroup(ctx)
	ready := make(chan struct{})
	sessions := make(map[entity.Type]*typeSession, len(m.all))
	for _, r := range m.all {
		ts := newTypeSession(r, m.deps)
		sessions[r.entityType()] = ts
		g.Go(scanLoop{t: ts, ready: ready})
		for range r.options().Workers {
			g.Go(workLoop{t: ts})
		}
	}
	g.Go(dispatcher{listener: m.deps.Listener, clock: m.deps.Clock, retry: m.listenRetry, sessions: sessions, ready: ready})
	return g.Wait()
}

// dispatcher turns the notifications into wake-ups of the type sessions. It closes ready
// once its first Listen returned, so the scans start after a change made from then on
// notifies. When Listen fails or its channel closes, it listens again after retry and
// wakes every type session.
type dispatcher struct {
	listener Listener
	clock    Clock
	retry    time.Duration
	sessions map[entity.Type]*typeSession
	ready    chan struct{}
}

func (d dispatcher) Name() string { return "dispatch" }

func (d dispatcher) Run(ctx context.Context) error {
	ch, ok := d.listen(ctx)
	close(d.ready)
	for {
		if ok {
			d.receive(ctx, ch)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-d.clock.After(d.retry):
		}
		if ch, ok = d.listen(ctx); ok {
			// A notification may have been missed while it did not listen.
			d.wakeAll()
		}
	}
}

func (d dispatcher) listen(ctx context.Context) (<-chan worker.Notification, bool) {
	ch, err := d.listener.Listen(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.WarnContext(ctx, "listen failed", "error", err)
		}
		return nil, false
	}
	slog.InfoContext(ctx, "listening")
	return ch, true
}

// receive wakes the type sessions until the channel closes or ctx ends.
func (d dispatcher) receive(ctx context.Context, ch <-chan worker.Notification) {
	for {
		select {
		case <-ctx.Done():
			return
		case n, ok := <-ch:
			if !ok {
				if ctx.Err() == nil {
					slog.WarnContext(ctx, "listener closed")
				}
				return
			}
			d.wake(n)
		}
	}
}

func (d dispatcher) wake(n worker.Notification) {
	if n.Reconnected {
		d.wakeAll()
		return
	}
	if ts, ok := d.sessions[n.Type]; ok {
		ts.wakeUp()
	}
}

func (d dispatcher) wakeAll() {
	for _, ts := range d.sessions {
		ts.wakeUp()
	}
}
