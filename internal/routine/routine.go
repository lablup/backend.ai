package routine

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Group runs routines that share one context. Build it with NewGroup.
type Group struct {
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	once sync.Once
	err  error
}

// NewGroup returns a group and the context its routines receive. The context ends
// when a routine fails or Wait returns.
func NewGroup(ctx context.Context) (*Group, context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	return &Group{ctx: ctx, cancel: cancel}, ctx
}

// Go starts fn in a new goroutine. name appears in the error of fn.
func (g *Group) Go(name string, fn func(ctx context.Context) error) {
	g.wg.Add(1)
	go g.run(name, fn)
}

func (g *Group) run(name string, fn func(ctx context.Context) error) {
	defer g.wg.Done()
	err := g.call(name, fn)
	if err == nil || errors.Is(err, context.Canceled) && g.ctx.Err() != nil {
		return
	}
	g.once.Do(func() {
		g.err = err
		g.cancel()
	})
}

// call runs fn and returns its error wrapped with name, or the panic as an error.
func (g *Group) call(name string, fn func(ctx context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("routine %s panicked: %v", name, r)
		}
	}()
	if err := fn(g.ctx); err != nil {
		return fmt.Errorf("routine %s: %w", name, err)
	}
	return nil
}

// Wait blocks until every routine returns and returns the first error.
func (g *Group) Wait() error {
	g.wg.Wait()
	g.cancel()
	return g.err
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
