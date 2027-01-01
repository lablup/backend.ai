package app_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/frametest"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// captureLogs makes the logger of the process (what Main sets up) write to the returned
// buffer until the test ends.
func captureLogs(t *testing.T) (*logBuffer, *slog.Logger) {
	t.Helper()
	logs := newLogBuffer()
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
	return logs, app.SetupLogger(logs)
}

// TestLogsGoToTheProcessLogger checks that the start log of run, the request log of the
// middleware and the error log of the api layer reach one logger.
//
//nolint:paralleltest // SetupLogger replaces the default logger
func TestLogsGoToTheProcessLogger(t *testing.T) {
	logs, log := captureLogs(t)

	args := []string{"-listen", "127.0.0.1:0", "-postgres-url", databaseURL(t)}
	var stderr bytes.Buffer
	code := runUntilStarted(t, logs, func(ctx context.Context) int {
		return app.RunWithLogger(ctx, args, &stderr, log)
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	h := frameAPIWith(failingCreate{frametest.NewMemory()})
	if rec := restCreate(h, `{"name":"a"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("REST status = %d, want 500", rec.Code)
	}

	for _, want := range []string{`msg="manager started"`, `msg=request `, `msg="request failed"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the process logger lacks %s:\n%s", want, logs)
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want nothing outside the logger", stderr.String())
	}
}

// panicCreate panics with a value that is not an error.
type panicCreate struct{ frametest.Ops }

func (panicCreate) Create(context.Context, frametest.CreateInput) (frametest.Frame, error) {
	panic("boom")
}

//nolint:paralleltest // captureLogs replaces the default logger
func TestGraphQLPanicIsLoggedWithTheValueAndTheStack(t *testing.T) {
	logs, _ := captureLogs(t)
	h := frameAPIWith(panicCreate{frametest.NewMemory()})

	got := gql(t, h, `mutation { createFrame(input: {name: "a"}) { id } }`)

	text := logs.String()
	if !strings.Contains(text, "graphql resolver panicked") || !strings.Contains(text, "panic=boom") {
		t.Errorf("the log lacks the panic value:\n%s", text)
	}
	if !strings.Contains(text, "stack=") || !strings.Contains(text, "logging_test.go") {
		t.Errorf("the log lacks the stack:\n%s", text)
	}
	if body := fmt.Sprint(got); strings.Contains(body, "boom") || strings.Contains(body, "goroutine") {
		t.Errorf("the response shows the panic value or the stack: %s", body)
	}
}
