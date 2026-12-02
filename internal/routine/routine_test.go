package routine_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lablup/backend.ai/internal/routine"
)

func TestWaitJoinsAllRoutines(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	var done atomic.Int32
	for _, name := range []string{"a", "b", "c"} {
		g.Go(name, func(context.Context) error {
			done.Add(1)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		t.Fatalf("Wait() error = %v", err)
	}
	if got := done.Load(); got != 3 {
		t.Errorf("routines finished = %d, want 3", got)
	}
}

func TestZeroRoutines(t *testing.T) {
	g, ctx := routine.NewGroup(t.Context())
	if err := g.Wait(); err != nil {
		t.Fatalf("Wait() error = %v", err)
	}
	if ctx.Err() == nil {
		t.Error("the context is not cancelled after Wait")
	}
}

func TestFirstErrorCancelsOthers(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	errBoom := errors.New("boom")
	var cancelled atomic.Bool
	started := make(chan struct{})
	g.Go("waiter", func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		cancelled.Store(true)
		return ctx.Err()
	})
	g.Go("failer", func(context.Context) error {
		<-started
		return errBoom
	})

	err := g.Wait()
	if !errors.Is(err, errBoom) {
		t.Fatalf("Wait() error = %v, want %v", err, errBoom)
	}
	if !strings.Contains(err.Error(), "failer") {
		t.Errorf("Wait() error = %q, want the routine name", err)
	}
	if !cancelled.Load() {
		t.Error("the other routine was not cancelled")
	}
}

func TestPanicBecomesError(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	g.Go("crasher", func(context.Context) error { panic("kaboom") })

	err := g.Wait()
	if err == nil || !strings.Contains(err.Error(), "crasher") || !strings.Contains(err.Error(), "kaboom") {
		t.Errorf("Wait() error = %v, want the routine name and the panic value", err)
	}
}

func TestCanceledAfterContextDoneIsNotAnError(t *testing.T) {
	parent, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	g, _ := routine.NewGroup(parent)
	g.Go("loop", func(ctx context.Context) error {
		<-ctx.Done()
		return context.Canceled
	})
	if err := g.Wait(); err != nil {
		t.Errorf("Wait() error = %v, want nil", err)
	}
}

func TestWaitContextFinishesFirst(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	g.Go("quick", func(context.Context) error { return nil })
	if err := g.WaitContext(t.Context()); err != nil {
		t.Errorf("WaitContext() error = %v, want nil", err)
	}
}

func TestWaitContextReturnsFirstRoutineError(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	errBoom := errors.New("boom")
	g.Go("failer", func(context.Context) error { return errBoom })
	if err := g.WaitContext(t.Context()); !errors.Is(err, errBoom) {
		t.Errorf("WaitContext() error = %v, want %v", err, errBoom)
	}
}

func TestWaitContextContextEndsFirst(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	release := make(chan struct{})
	g.Go("stuck", func(context.Context) error {
		<-release
		return nil
	})
	expired, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	if err := g.WaitContext(expired); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("WaitContext() error = %v, want DeadlineExceeded", err)
	}
	close(release)
	if err := g.Wait(); err != nil {
		t.Errorf("Wait() after release error = %v, want nil", err)
	}
}

func TestCanceledWithLiveContextIsAnError(t *testing.T) {
	g, _ := routine.NewGroup(t.Context())
	g.Go("loop", func(context.Context) error { return context.Canceled })
	if err := g.Wait(); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait() error = %v, want context.Canceled", err)
	}
}
