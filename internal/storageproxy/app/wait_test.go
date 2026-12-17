package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	if err := wait(group, g, time.Second); !errors.Is(err, boom) {
		t.Errorf("wait() = %v, want the error of the routine", err)
	}
}

func TestWaitFailsWhenARoutineDoesNotStop(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	g, group := routine.NewGroup(t.Context())
	g.Go(funcRoutine{run: func(context.Context) error { <-release; return nil }})
	started := time.Now()
	g.Stop()
	err := wait(group, g, 10*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait() = %v, want a deadline error", err)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("wait took %s", took)
	}
}

func TestTwoVolumesWithTheSameOrANestedRootAreRefused(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string]string{"same": root + "/.", "nested": filepath.Join(root, "inner"), "enclosing": filepath.Dir(root)} {
		if err := sameRoot([]volume.Location{{Name: "a", Root: root}, {Name: "b", Root: other}}); err == nil {
			t.Errorf("%s: sameRoot() = nil, want an error", name)
		}
	}
	if err := sameRoot([]volume.Location{{Name: "a", Root: root}, {Name: "b", Root: t.TempDir()}}); err != nil {
		t.Errorf("sameRoot() = %v for two roots", err)
	}
}
