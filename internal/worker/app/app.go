package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	errs    []error
	started bool
	stopped bool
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
	runCtx, err := w.markStarted(ctx)
	if err != nil {
		return err
	}
	for _, l := range append(append([]loop(nil), w.runtimes...), w.reconcilers...) {
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			if err := l(runCtx); err != nil && !errors.Is(err, context.Canceled) {
				w.recordError(err)
			}
		}()
	}
	return nil
}

// markStarted creates the context of the loops. Stop ends it.
func (w *Worker) markStarted(ctx context.Context) (context.Context, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.started || w.stopped {
		return nil, errors.New("worker is already started or stopped")
	}
	w.started = true
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	w.cancel = cancel
	return runCtx, nil
}

func (w *Worker) recordError(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.errs = append(w.errs, err)
}

// markStopped records the stop and returns the function that ends the loops, nil
// when Start did not run. already is true when Stop ran before.
func (w *Worker) markStopped() (endLoops context.CancelFunc, already bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stopped {
		return nil, true
	}
	w.stopped = true
	return w.cancel, false
}

func (w *Worker) recordedErrors() []error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.errs)
}

// Stop ends the loops, waits for them until ctx ends, and closes the pool.
func (w *Worker) Stop(ctx context.Context) error {
	endLoops, already := w.markStopped()
	if already {
		return nil
	}

	var errs []error
	if endLoops != nil {
		endLoops()
		done := make(chan struct{})
		go func() {
			w.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-ctx.Done():
			errs = append(errs, fmt.Errorf("wait for the loops: %w", ctx.Err()))
		}
	}
	w.pool.Close()
	return errors.Join(append(errs, w.recordedErrors()...)...)
}
