package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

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

// loop is one long-running piece of the worker. It runs until ctx ends.
type loop func(ctx context.Context) error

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
	end     context.CancelFunc
	results chan error
	n       int
}

// New opens the connection pool and builds the reconcilers and the runtimes.
func New(ctx context.Context, c Completed) (*Worker, error) {
	pool, err := postgres.Open(ctx, c.postgres)
	if err != nil {
		return nil, err
	}
	return &Worker{pool: pool}, nil
}

// Start runs every reconciler and runtime in its own goroutine and returns.
func (w *Worker) Start(ctx context.Context) error {
	runCtx, loops, err := w.markStarted(ctx)
	if err != nil {
		return err
	}
	for _, l := range loops {
		go w.run(runCtx, l)
	}
	return nil
}

// run runs l until ctx ends and reports its result. Stop receives the results.
func (w *Worker) run(ctx context.Context, l loop) {
	w.running.results <- l(ctx)
}

// markStarted creates the context of the loops and the channel of their results.
// Stop ends the context.
func (w *Worker) markStarted(ctx context.Context) (context.Context, []loop, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started || w.stopped {
		return nil, nil, errors.New("worker is already started or stopped")
	}
	w.started = true
	loops := append(append([]loop(nil), w.runtimes...), w.reconcilers...)
	runCtx, end := context.WithCancel(context.WithoutCancel(ctx))
	w.running = running{end: end, results: make(chan error, len(loops)), n: len(loops)}
	return runCtx, loops, nil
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

// Stop ends the loops, waits for each of them until ctx ends, and closes the pool.
func (w *Worker) Stop(ctx context.Context) error {
	r, already := w.markStopped()
	if already {
		return nil
	}

	var errs []error
	if r != nil {
		r.end()
		for range r.n {
			select {
			case err := <-r.results:
				if err != nil && !errors.Is(err, context.Canceled) {
					errs = append(errs, err)
				}
			case <-ctx.Done():
				errs = append(errs, fmt.Errorf("wait for the loops: %w", ctx.Err()))
				w.pool.Close()
				return errors.Join(errs...)
			}
		}
	}
	w.pool.Close()
	return errors.Join(errs...)
}
