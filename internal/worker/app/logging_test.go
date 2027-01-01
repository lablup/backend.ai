package app_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/worker/app"
)

// TestLogsGoToTheProcessLogger checks that the logger Main sets up is the default
// logger and the one run logs through.
//
//nolint:paralleltest // sets the default logger of the process
func TestLogsGoToTheProcessLogger(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	log := app.SetupLogger(&logs)

	ctx, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	var stderr bytes.Buffer
	if code := app.RunWithLogger(ctx, []string{"-postgres-url", unreachableURL}, &stderr, log); code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	slog.Info("from another package")

	for _, want := range []string{`msg="worker started"`, `msg="worker stopped"`, `msg="from another package"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the process logger lacks %s:\n%s", want, &logs)
		}
	}
}
