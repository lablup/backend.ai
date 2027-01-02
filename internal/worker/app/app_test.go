package app_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/store/common/db"
	listenstore "github.com/lablup/backend.ai/internal/store/worker/listen"
	"github.com/lablup/backend.ai/internal/worker/app"
	"github.com/lablup/backend.ai/internal/worker/environment"
	fairsharemachine "github.com/lablup/backend.ai/internal/worker/machines/fairshare"
)

// unreachableURL is a valid URL no server answers: the pool opens lazily, so the
// skeleton starts and stops without a database.
const unreachableURL = "postgres://u:p@127.0.0.1:1/db"

func completed(t *testing.T) app.Completed {
	t.Helper()
	c, err := app.Options{Postgres: db.Options{URL: unreachableURL}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOptionsCompleteErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts app.Options
	}{
		{name: "missing postgres url", opts: app.Options{}},
		{name: "negative shutdown timeout", opts: app.Options{
			Postgres:        db.Options{URL: unreachableURL},
			ShutdownTimeout: -time.Second,
		}},
		{name: "negative session wait timeout", opts: app.Options{Postgres: db.Options{URL: unreachableURL}, SessionWaitTimeout: -time.Second}},
		{name: "negative lease ttl", opts: app.Options{Postgres: db.Options{URL: unreachableURL}, LeaseTTL: -time.Second}},
		{name: "negative acquire delay", opts: app.Options{Postgres: db.Options{URL: unreachableURL}, AcquireDelay: -time.Second}},
		{name: "negative machine workers", opts: app.Options{Postgres: db.Options{URL: unreachableURL}, Machine: reconcile.Options{Workers: -1}}},
		{name: "backoff base above the default maximum", opts: app.Options{
			Postgres: db.Options{URL: unreachableURL},
			Machine:  reconcile.Options{Backoff: reconcile.Backoff{Base: time.Hour}},
		}},
		{name: "metric store url without a scheme", opts: app.Options{Postgres: db.Options{URL: unreachableURL}, MetricStoreURL: "prometheus:9090"}},
		{name: "negative listen retry", opts: app.Options{Postgres: db.Options{URL: unreachableURL}, Listen: listenstore.Options{Retry: -time.Second}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.opts.Complete(); err == nil {
				t.Error("Complete() error = nil, want an error")
			}
		})
	}
}

func TestOptionsCompleteDefaults(t *testing.T) {
	t.Parallel()
	if _, err := (app.Options{Postgres: db.Options{URL: unreachableURL}}).Complete(); err != nil {
		t.Errorf("Complete() with the url only: %v", err)
	}
}

func TestMetricStoreURLIsOptional(t *testing.T) {
	t.Parallel()
	if _, err := (app.Options{Postgres: db.Options{URL: unreachableURL}, MetricStoreURL: "http://prometheus:9090"}).Complete(); err != nil {
		t.Errorf("Complete() with a metric store url: %v", err)
	}
}

func TestWorkerRegistersTheFairShareRoutines(t *testing.T) {
	t.Parallel()
	w, err := app.New(t.Context(), completed(t))
	if err != nil {
		t.Fatal(err)
	}
	got := app.Routines(w)
	for _, name := range []string{fairsharemachine.ObserveName, fairsharemachine.CalculateName} {
		if !slices.Contains(got, name) {
			t.Errorf("Routines() = %v, want %q in it", got, name)
		}
	}
}

// Without the watches a worker answers only for the environments whose lease it holds.
func TestWorkerRunsTheWatchesOfTheEnvironments(t *testing.T) {
	t.Parallel()
	c, err := app.Options{Postgres: db.Options{URL: unreachableURL}, Environments: &app.EnvironmentsOptions{AllowFake: true}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if got := app.Runtimes(w); !slices.Contains(got, new(environment.Watches).Name()) {
		t.Errorf("Runtimes() = %v, want the watches of the environments in it", got)
	}
}

func TestFairShareIntervals(t *testing.T) {
	t.Parallel()
	o, err := app.ParseOptions([]string{"-fair-share-observe-interval", "30s", "-fair-share-calculate-interval", "2m"})
	if err != nil {
		t.Fatal(err)
	}
	if o.FairShareObserve.Interval != 30*time.Second || o.FairShareCalculate.Interval != 2*time.Minute {
		t.Errorf("intervals = %s, %s, want 30s and 2m", o.FairShareObserve.Interval, o.FairShareCalculate.Interval)
	}
	_, err = (app.Options{Postgres: db.Options{URL: unreachableURL}, FairShareObserve: fairsharemachine.Options{Interval: -time.Second}}).Complete()
	if err == nil || !strings.Contains(err.Error(), "-fair-share-observe-interval") {
		t.Errorf("Complete() with a negative interval error = %v, want one that names the flag", err)
	}
}

func TestWorkerStartStop(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := app.New(ctx, completed(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := w.Start(ctx); err == nil {
		t.Error("second Start() error = nil, want an error")
	}
	stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := w.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := w.Stop(stopCtx); err != nil {
		t.Errorf("second Stop() error = %v, want nil", err)
	}
}

func TestWorkerStopWithoutStart(t *testing.T) {
	t.Parallel()
	w, err := app.New(t.Context(), completed(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Stop(t.Context()); err != nil {
		t.Errorf("Stop() error = %v", err)
	}
}

// TestMainReturnsOnContextCancel runs until the deadline of the context ends and
// checks that Run returns with exit code 0.
func TestMainReturnsOnContextCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	args := []string{"-postgres-url", unreachableURL}
	var stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- app.Run(ctx, args, func(string) string { return "" }, &stderr) }()

	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after the context ended")
	}
}

func TestMainReadsEnvironment(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	env := map[string]string{"BACKEND_AI_POSTGRES_URL": unreachableURL}
	var stderr bytes.Buffer
	if code := app.Run(ctx, nil, func(k string) string { return env[k] }, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
}

func TestWorkerStopJoinsLoops(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := app.New(ctx, completed(t))
	if err != nil {
		t.Fatal(err)
	}
	var exited atomic.Int32
	blocking := func(ctx context.Context) error {
		<-ctx.Done()
		exited.Add(1)
		return ctx.Err()
	}
	errLoop := errors.New("loop failed")
	w.AddRuntime(blocking)
	w.AddReconciler(blocking)
	w.AddReconciler(func(context.Context) error { return errLoop })
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}

	stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err = w.Stop(stopCtx)
	if got := exited.Load(); got != 2 {
		t.Errorf("loops exited before Stop returned = %d, want 2", got)
	}
	if !errors.Is(err, errLoop) {
		t.Errorf("Stop() error = %v, want %v", err, errLoop)
	}
}

func TestWorkerStopTimesOut(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := app.New(ctx, completed(t))
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	defer close(release)
	w.AddRuntime(func(context.Context) error {
		<-release
		return nil
	})
	if err := w.Start(ctx); err != nil {
		t.Fatal(err)
	}
	stopCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if err := w.Stop(stopCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Stop() error = %v, want DeadlineExceeded", err)
	}
}

func TestMainBadInput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
	}{
		{name: "missing postgres url", args: nil},
		{name: "unknown flag", args: []string{"-nope"}},
		{name: "max conns out of range", args: []string{"-postgres-max-conns", "99999999999"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code := app.Run(t.Context(), tt.args, func(string) string { return "" }, &stderr)
			if code != 2 {
				t.Errorf("exit code = %d, want 2", code)
			}
			if stderr.Len() == 0 {
				t.Error("nothing was written to stderr")
			}
		})
	}
}

func TestWorkerDoneClosesWhenALoopFails(t *testing.T) {
	t.Parallel()
	w, err := app.New(t.Context(), completed(t))
	if err != nil {
		t.Fatal(err)
	}
	if w.Done() != nil {
		t.Fatal("Done before Start is not nil")
	}
	errLoop := errors.New("loop failed")
	w.AddRuntime(func(context.Context) error { return errLoop })
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done did not close after a loop failed")
	}
	if err := w.Stop(t.Context()); !errors.Is(err, errLoop) {
		t.Fatalf("Stop() error = %v, want %v", err, errLoop)
	}
}
