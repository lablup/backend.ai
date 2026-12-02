package app

import (
	"context"
	"io"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, getenv, stderr)
}

// AddReconciler adds a loop to the reconcilers before Start.
func (w *Worker) AddReconciler(f func(ctx context.Context) error) {
	w.reconcilers = append(w.reconcilers, loop{name: "reconciler", run: f})
}

// AddRuntime adds a loop to the runtimes before Start.
func (w *Worker) AddRuntime(f func(ctx context.Context) error) {
	w.runtimes = append(w.runtimes, loop{name: "runtime", run: f})
}
