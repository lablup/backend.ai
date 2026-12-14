package routine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"golang.org/x/sync/errgroup"
)

// Group runs routines that share one context. Build it with NewGroup.
type Group struct {
	ctx     context.Context
	cancel  context.CancelFunc
	eg      *errgroup.Group
	running atomic.Int32
	done    chan struct{}
	once    sync.Once
}

// NewGroup returns a group and the context its routines receive. The context ends
// when a routine fails, Stop is called or Wait returns.
func NewGroup(ctx context.Context) (*Group, context.Context) {
	base, cancel := context.WithCancel(ctx)
	eg, ctx := errgroup.WithContext(base)
	return &Group{ctx: ctx, cancel: cancel, eg: eg, done: make(chan struct{})}, ctx
}

// Routine is a task a Group runs in its own goroutine.
type Routine interface {
	// Name names the routine in its error and its panic.
	Name() string
	// Run runs the task until ctx ends or the task fails.
	Run(ctx context.Context) error
}

// Go starts r in a new goroutine.
func (g *Group) Go(r Routine) {
	g.running.Add(1)
	g.eg.Go(func() error {
		defer g.returned()
		err := g.call(r)
		if errors.Is(err, context.Canceled) && g.ctx.Err() != nil {
			return nil
		}
		return err
	})
}

// call runs r and returns its error wrapped with its name, or the panic as an error.
func (g *Group) call(r Routine) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("routine %s panicked: %v", r.Name(), v)
		}
	}()
	if err := r.Run(g.ctx); err != nil {
		return fmt.Errorf("routine %s: %w", r.Name(), err)
	}
	return nil
}

// Stop ends the context of the routines. It does not wait for them; call Wait.
func (g *Group) Stop() {
	g.cancel()
}

// Done returns a channel that is closed when the routines started with Go have all
// returned, a panic included. Start the routines before any of them can return; Done does
// not reopen.
func (g *Group) Done() <-chan struct{} {
	return g.done
}

func (g *Group) returned() {
	if g.running.Add(-1) == 0 {
		g.once.Do(func() { close(g.done) })
	}
}

// Wait blocks until every routine returns and returns the first error.
func (g *Group) Wait() error {
	defer g.cancel()
	return g.eg.Wait()
}

// WaitContext is Wait that gives up when ctx ends: it returns the result of the
// group once every routine returned, or the error of ctx when ctx ends first. The
// routines are not stopped; the caller cancels their context. The goroutine it
// starts ends when the last routine returns.
func (g *Group) WaitContext(ctx context.Context) error {
	done := make(chan error, 1)
	go func() { done <- g.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("wait for routines: %w", ctx.Err())
	}
}
