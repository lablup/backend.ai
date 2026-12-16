// Package agentlost is the routine that marks an agent LOST when its heartbeat stopped. Every
// CheckInterval it asks the store to set the agents whose last report is older than
// HeartbeatTimeout, a batch at a time, until a batch is not full. The store call is behind
// the Store interface, so a test runs the routine with a fake.
package agentlost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the routine name and the lease name.
const Name = "agent_lost"

// Store marks the agents whose last report is before a time.
type Store interface {
	MarkLost(ctx context.Context, before time.Time, limit int32) (int, error)
}

// Options are the tunables of the routine.
type Options struct {
	// HeartbeatTimeout is how long an agent may stay silent before it is LOST.
	HeartbeatTimeout time.Duration
	// CheckInterval is the time between two checks.
	CheckInterval time.Duration
	// Batch is the number of agents one store call marks.
	Batch int32
}

// Validate checks the options.
func (o Options) Validate() error {
	if o.HeartbeatTimeout <= 0 || o.CheckInterval <= 0 || o.Batch <= 0 {
		return fmt.Errorf("agent lost options: heartbeat timeout, check interval and batch must be positive: %+v", o)
	}
	return nil
}

// Routine runs the check. Build it with New.
type Routine struct {
	store Store
	clock reconcile.Clock
	opts  Options
}

// New returns the Routine.
func New(store Store, clock reconcile.Clock, opts Options) (*Routine, error) {
	switch {
	case store == nil || clock == nil:
		return nil, errors.New("agent lost: store and clock are required")
	}
	if err := opts.Validate(); err != nil {
		return nil, err
	}
	return &Routine{store: store, clock: clock, opts: opts}, nil
}

// Name returns the routine name.
func (*Routine) Name() string { return Name }

// Run checks until ctx ends. A failed check is logged and the next one runs after the interval.
func (r *Routine) Run(ctx context.Context) error {
	for {
		if err := r.Check(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "agent heartbeat check failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.clock.After(r.opts.CheckInterval):
		}
	}
}

// Check marks the silent agents, a batch at a time, and returns the first error.
func (r *Routine) Check(ctx context.Context) error {
	before := r.clock.Now().Add(-r.opts.HeartbeatTimeout)
	for {
		n, err := r.store.MarkLost(ctx, before, r.opts.Batch)
		if err != nil {
			return err
		}
		if int64(n) < int64(r.opts.Batch) {
			return nil
		}
	}
}
