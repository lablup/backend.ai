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
// an empty holder, a lease TTL that is not positive, or a missing Deps field.
func NewWorker(cfg Config, deps Deps) (*Worker, error) {
	switch {
	case cfg.Holder == "":
		return nil, errors.New("holder must not be empty")
	case cfg.LeaseTTL <= 0:
		return nil, fmt.Errorf("lease ttl must be positive: %s", cfg.LeaseTTL)
	case deps.Leases == nil || deps.Notifications == nil || deps.Failures == nil || deps.Clock == nil:
		return nil, errors.New("leases, notifications, failures and clock must be set")
	}
	job := &machines{deps: deps}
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
	deps Deps
	all  []runner
}

func (m *machines) Name() string { return "machines" }

func (m *machines) Run(ctx context.Context) error {
	g, _ := routine.NewGroup(ctx)
	sessions := make(map[entity.Type]*typeSession, len(m.all))
	for _, r := range m.all {
		ts := newTypeSession(r, m.deps)
		sessions[r.entityType()] = ts
		g.Go(scanLoop{t: ts})
		for range r.options().Workers {
			g.Go(workLoop{t: ts})
		}
	}
	g.Go(dispatcher{notes: m.deps.Notifications, sessions: sessions})
	return g.Wait()
}

// dispatcher turns the notifications into wake-ups of the type sessions. A Connected
// notification wakes every type session.
type dispatcher struct {
	notes    <-chan worker.Notification
	sessions map[entity.Type]*typeSession
}

func (d dispatcher) Name() string { return "dispatch" }

// Run wakes the type sessions until ctx ends. When the channel closes it stops waking them,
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
}

func (d dispatcher) wakeAll() {
	for _, ts := range d.sessions {
		ts.wakeUp()
	}
}
