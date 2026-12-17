package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/routine"
	"github.com/lablup/backend.ai/internal/storageproxy/volume"
)

type funcRoutine struct {
	run func(ctx context.Context) error
}

func (funcRoutine) Name() string { return "test" }

func (f funcRoutine) Run(ctx context.Context) error { return f.run(ctx) }

func TestWaitReturnsTheErrorOfAFailedRoutine(t *testing.T) {
	g, group := routine.NewGroup(t.Context())
	boom := errors.New("boom")
	g.Go(funcRoutine{run: func(ctx context.Context) error { <-ctx.Done(); return nil }})
	g.Go(funcRoutine{run: func(context.Context) error { return boom }})
	if err := wait(g, group, time.Second); !errors.Is(err, boom) {
		t.Errorf("wait() = %v, want the error of the routine", err)
	}
}

func TestWaitFailsWhenARoutineDoesNotStop(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	g, group := routine.NewGroup(ctx)
	g.Go(funcRoutine{run: func(context.Context) error { <-release; return nil }})
	started := time.Now()
	stop := struct{ cancel context.CancelFunc }{cancel}
	stop.cancel()
	err := wait(g, group, 10*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait() = %v, want a deadline error", err)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("wait took %s", took)
	}
}

func TestTwoVolumesWithTheSameRootAreRefused(t *testing.T) {
	root := t.TempDir()
	err := sameRoot([]volume.Location{{Name: "a", Root: root}, {Name: "b", Root: root + "/."}})
	if err == nil {
		t.Fatal("sameRoot() = nil, want an error")
	}
	if err := sameRoot([]volume.Location{{Name: "a", Root: root}, {Name: "b", Root: t.TempDir()}}); err != nil {
		t.Errorf("sameRoot() = %v for two roots", err)
	}
}
