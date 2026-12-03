package routine

import (
	"context"
	"errors"
	"fmt"

	"golang.org/x/sync/errgroup"
)

// Group runs routines that share one context. Build it with NewGroup.
type Group struct {
	ctx context.Context
	eg  *errgroup.Group
}

// NewGroup returns a group and the context its routines receive. The context ends
// when a routine fails or Wait returns.
func NewGroup(ctx context.Context) (*Group, context.Context) {
	eg, ctx := errgroup.WithContext(ctx)
	return &Group{ctx: ctx, eg: eg}, ctx
}

// Go starts fn in a new goroutine. name appears in the error of fn.
func (g *Group) Go(name string, fn func(ctx context.Context) error) {
	g.eg.Go(func() error {
		err := g.call(name, fn)
		if errors.Is(err, context.Canceled) && g.ctx.Err() != nil {
			return nil
		}
		return err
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
