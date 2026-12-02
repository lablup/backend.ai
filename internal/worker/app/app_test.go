package app_test

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/worker/app"
)

// unreachableURL is a valid URL no server answers: the pool opens lazily, so the
// skeleton starts and stops without a database.
const unreachableURL = "postgres://u:p@127.0.0.1:1/db"

func completed(t *testing.T) app.Completed {
	t.Helper()
	c, err := app.Options{Postgres: postgres.Options{URL: unreachableURL}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOptionsCompleteErrors(t *testing.T) {
	tests := []struct {
		name string
		opts app.Options
	}{
		{name: "missing postgres url", opts: app.Options{}},
		{name: "negative shutdown timeout", opts: app.Options{
			Postgres:        postgres.Options{URL: unreachableURL},
			ShutdownTimeout: -time.Second,
		}},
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
	if _, err := (app.Options{Postgres: postgres.Options{URL: unreachableURL}}).Complete(); err != nil {
		t.Errorf("Complete() with the url only: %v", err)
	}
}

func TestWorkerStartStop(t *testing.T) {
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
	w, err := app.New(t.Context(), completed(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Stop(t.Context()); err != nil {
		t.Errorf("Stop() error = %v", err)
	}
}

// signalWriter closes started once the text "started" is written.
type signalWriter struct {
	once    sync.Once
	started chan struct{}
}

func (w *signalWriter) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("started")) {
		w.once.Do(func() { close(w.started) })
	}
	return len(p), nil
}

func TestMainReturnsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stderr := &signalWriter{started: make(chan struct{})}
	args := []string{"-postgres-url", unreachableURL}
	done := make(chan int, 1)
	go func() { done <- app.Run(ctx, args, func(string) string { return "" }, stderr) }()

	select {
	case <-stderr.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker did not start")
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code = %d, want 0", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after the context was cancelled")
	}
}

func TestMainReadsEnvironment(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	env := map[string]string{"BACKEND_AI_POSTGRES_URL": unreachableURL}
	var stderr bytes.Buffer
	if code := app.Run(ctx, nil, func(k string) string { return env[k] }, &stderr); code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
}

func TestMainBadInput(t *testing.T) {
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
