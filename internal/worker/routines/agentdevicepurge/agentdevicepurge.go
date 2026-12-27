// Package agentdevicepurge is the routine that deletes the devices of the agents that have been
// gone for Retention and that no kernel record refers to. A node that was removed sends no report,
// so the deletion does not wait for one. Every CheckInterval it deletes a batch at a time, until a
// batch is not full. The store call is behind the Store interface, so a test runs the routine with
// a fake.
package agentdevicepurge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/reconcile"
)

// Name is the routine name and the lease name.
const Name = "agent_device_purge"

// Store deletes the devices gone for longer than a time.
type Store interface {
	PurgeGoneDevices(ctx context.Context, retention time.Duration, limit int32) (int, error)
}

// Options are the tunables of the routine.
type Options struct {
	// Retention is how long a device stays after it is gone.
	Retention time.Duration
	// CheckInterval is the time between two checks.
	CheckInterval time.Duration
	// Batch is the number of devices one store call deletes.
	Batch int32
}

// Validate checks the options.
func (o Options) Validate() error {
	if o.Retention <= 0 || o.CheckInterval <= 0 || o.Batch <= 0 {
		return fmt.Errorf("agent device purge options: retention, check interval and batch must be positive: %+v", o)
	}
	return nil
}

// Routine runs the deletion. Build it with New.
type Routine struct {
	store Store
	clock reconcile.Clock
	opts  Options
}

// New returns the Routine.
func New(store Store, clock reconcile.Clock, opts Options) (*Routine, error) {
	if store == nil || clock == nil {
		return nil, errors.New("agent device purge: store and clock are required")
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
			slog.ErrorContext(ctx, "deletion of the gone devices failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.clock.After(r.opts.CheckInterval):
		}
	}
}

// Check deletes the gone devices, a batch at a time, and returns the first error.
func (r *Routine) Check(ctx context.Context) error {
	for {
		n, err := r.store.PurgeGoneDevices(ctx, r.opts.Retention, r.opts.Batch)
		if err != nil {
			return err
		}
		if int64(n) < int64(r.opts.Batch) {
			return nil
		}
	}
}
