package app

import (
	"context"
	"io"
	"log/slog"
)

// Run is run for the tests.
func Run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	return run(ctx, args, process{getenv: getenv, stderr: stderr, log: slog.New(slog.NewTextHandler(stderr, nil))})
}

// SetupLogger is setupLogger for the tests.
func SetupLogger(w io.Writer) *slog.Logger { return setupLogger(w) }

// RunWithLogger is run with the given logger and no environment.
func RunWithLogger(ctx context.Context, args []string, stderr io.Writer, log *slog.Logger) int {
	return run(ctx, args, process{getenv: func(string) string { return "" }, stderr: stderr, log: log})
}

// AddReconciler adds a loop to the reconcilers before Start.
func (w *Worker) AddReconciler(f func(ctx context.Context) error) {
	w.reconcilers = append(w.reconcilers, loop{name: "reconciler", run: f})
}

// AddRuntime adds a loop to the runtimes before Start.
func (w *Worker) AddRuntime(f func(ctx context.Context) error) {
	w.runtimes = append(w.runtimes, loop{name: "runtime", run: f})
}
