package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

const defaultShutdownTimeout = 30 * time.Second

// Options is the input of the worker. Complete fills the defaults and checks it.
type Options struct {
	Postgres postgres.Options
	// ShutdownTimeout is how long Main waits in Stop. Zero means 30s.
	ShutdownTimeout time.Duration
}

// Completed is the validated form of Options. Build it with Options.Complete.
type Completed struct {
	postgres        postgres.Config
	shutdownTimeout time.Duration
}

// Complete fills the defaults and validates the options.
func (o Options) Complete() (Completed, error) {
	if o.ShutdownTimeout < 0 {
		return Completed{}, fmt.Errorf("shutdown timeout must not be negative: %s", o.ShutdownTimeout)
	}
	if o.ShutdownTimeout == 0 {
		o.ShutdownTimeout = defaultShutdownTimeout
	}
	pg, err := o.Postgres.Complete()
	if err != nil {
		return Completed{}, err
	}
	return Completed{postgres: pg, shutdownTimeout: o.ShutdownTimeout}, nil
}

// loop is one long-running piece of the worker. run runs until its context ends.
type loop struct {
	name string
	run  func(ctx context.Context) error
}

// Worker is the worker: a connection pool and the loops of its reconcilers and runtimes.
type Worker struct {
	pool        *pgxpool.Pool
	reconcilers []loop
	runtimes    []loop

	mu      sync.Mutex
	running running
	started bool
	stopped bool
}

// running is the state of the started loops.
type running struct {
	end   context.CancelFunc
	group *routine.Group
}

// New opens the connection pool and builds the reconcilers and the runtimes.
func New(ctx context.Context, c Completed) (*Worker, error) {
	pool, err := postgres.Open(ctx, c.postgres)
	if err != nil {
		return nil, err
	}
	return &Worker{pool: pool}, nil
}

// Start runs every reconciler and runtime in its own routine and returns.
func (w *Worker) Start(ctx context.Context) error {
	group, loops, err := w.markStarted(ctx)
	if err != nil {
		return err
	}
	for _, l := range loops {
		group.Go(l.name, l.run)
	}
	return nil
}

// markStarted creates the group of the loops. Stop ends its context.
func (w *Worker) markStarted(ctx context.Context) (*routine.Group, []loop, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started || w.stopped {
		return nil, nil, errors.New("worker is already started or stopped")
	}
	w.started = true
	loops := append(append([]loop(nil), w.runtimes...), w.reconcilers...)
	runCtx, end := context.WithCancel(context.WithoutCancel(ctx))
	group, _ := routine.NewGroup(runCtx)
	w.running = running{end: end, group: group}
	return group, loops, nil
}

// markStopped records the stop and returns the started loops, nil when Start did not
// run. already is true when Stop ran before.
func (w *Worker) markStopped() (r *running, already bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return nil, true
	}
	w.stopped = true
	if !w.started {
		return nil, false
	}
	return &w.running, false
}

// Stop ends the loops, waits for them until ctx ends, and closes the pool.
func (w *Worker) Stop(ctx context.Context) error {
	r, already := w.markStopped()
	if already {
		return nil
	}
	defer w.pool.Close()
	if r == nil {
		return nil
	}

	r.end()
	done := make(chan error, 1)
	waiter, _ := routine.NewGroup(context.WithoutCancel(ctx))
	waiter.Go("wait-loops", func(context.Context) error {
		done <- r.group.Wait()
		return nil
	})
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("wait for the loops: %w", ctx.Err())
	}
}
