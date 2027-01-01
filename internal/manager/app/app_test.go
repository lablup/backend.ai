package app_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// unreachableURL is a valid URL no server answers: the pool opens lazily, so the
// skeleton starts and stops without a database.
const unreachableURL = "postgres://u:p@127.0.0.1:1/db"

func completed(t *testing.T) app.Completed {
	t.Helper()
	return completedAt(t, unreachableURL)
}

// databaseURL returns the URL of a migrated database. A server that starts reads the
// global entity, so a test that calls Start needs it; it is skipped under -short.
func databaseURL(t *testing.T) string {
	t.Helper()
	return dbtest.URL(t, migrationtest.New(t))
}

func completedAt(t *testing.T, url string) app.Completed {
	t.Helper()
	c, err := app.Options{
		ListenAddr: "127.0.0.1:0",
		Postgres:   db.Options{URL: url},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOptionsCompleteErrors(t *testing.T) {
	t.Parallel()
	pg := db.Options{URL: unreachableURL}
	tests := []struct {
		name string
		opts app.Options
	}{
		{name: "missing postgres url", opts: app.Options{}},
		{name: "listen addr without port", opts: app.Options{ListenAddr: "localhost", Postgres: pg}},
		{name: "negative shutdown timeout", opts: app.Options{Postgres: pg, ShutdownTimeout: -time.Second}},
		{name: "negative read header timeout", opts: app.Options{Postgres: pg, ReadHeaderTimeout: -time.Second}},
		{name: "node wait over 100ms", opts: app.Options{Postgres: pg, NodeWait: 101 * time.Millisecond}},
		{name: "metric store url without a scheme", opts: app.Options{Postgres: pg, MetricStoreURL: "prometheus:9090"}},
		{name: "negative node wait", opts: app.Options{Postgres: pg, NodeWait: -time.Millisecond}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.opts.Complete(); err == nil {
				t.Error("Complete() error = nil, want an error")
			}
		})
	}
}

func TestMetricStoreURLIsOptional(t *testing.T) {
	t.Parallel()
	pg := db.Options{URL: unreachableURL}
	if _, err := (app.Options{Postgres: pg, MetricStoreURL: "http://prometheus:9090"}).Complete(); err != nil {
		t.Errorf("Complete() with a metric store url: %v", err)
	}
	o, err := app.ParseOptions([]string{"-metric-store-url", "http://prometheus:9090"})
	if err != nil || o.MetricStoreURL != "http://prometheus:9090" {
		t.Errorf("flag = %+v, %v", o, err)
	}
}

func TestOptionsCompleteDefaults(t *testing.T) {
	t.Parallel()
	if _, err := (app.Options{Postgres: db.Options{URL: unreachableURL}}).Complete(); err != nil {
		t.Errorf("Complete() with the url only: %v", err)
	}
}

func TestServerStartStop(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, err := app.New(ctx, completedAt(t, databaseURL(t)))
	if err != nil {
		t.Fatal(err)
	}
	if s.Addr() != nil {
		t.Errorf("Addr() before Start = %v, want nil", s.Addr())
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx); err == nil {
		t.Error("second Start() error = nil, want an error")
	}

	resp, err := http.Get("http://" + s.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404 with no routes", resp.StatusCode)
	}

	stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if err := s.Stop(stopCtx); err != nil {
		t.Errorf("second Stop() error = %v, want nil", err)
	}
}

func TestServerStartsWithAnUnreachableStandby(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	c, err := app.Options{
		ListenAddr: "127.0.0.1:0",
		Postgres: db.Options{
			URL:                    databaseURL(t),
			StandbyURL:             unreachableURL,
			StandbyApplicationName: "standby-1",
			StandbyProbeInterval:   10 * time.Millisecond,
		},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get("http://" + s.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404 with no routes", resp.StatusCode)
	}
	stopCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.Stop(stopCtx); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
}

func TestServerStopWithoutStart(t *testing.T) {
	t.Parallel()
	s, err := app.New(t.Context(), completed(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Stop(t.Context()); err != nil {
		t.Errorf("Stop() error = %v", err)
	}
}

func TestServerHandler(t *testing.T) {
	t.Parallel()
	s, err := app.New(t.Context(), completedAt(t, databaseURL(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if s.Handler() != nil {
		t.Error("Handler() before Start is not nil: no handler exists before the stores")
	}
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	if h == nil {
		t.Fatal("Handler() after Start is nil")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status of / = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, app.APIPrefix+"/v2/domains/0196a5a0-0000-7000-8000-000000000000", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status of an /api request without an authenticator = %d, want 401", rec.Code)
	}
}

func TestServerNewBuildsNoHandler(t *testing.T) {
	t.Parallel()
	s, err := app.New(t.Context(), completed(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if s.Handler() != nil {
		t.Error("New built a handler")
	}
}

func TestServerStartListenError(t *testing.T) {
	t.Parallel()
	url := databaseURL(t)
	first, err := app.New(t.Context(), completedAt(t, url))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Stop(t.Context()) }()
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}

	c, err := app.Options{
		ListenAddr: first.Addr().String(),
		Postgres:   db.Options{URL: url},
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	second, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Stop(t.Context()) }()
	if err := second.Start(t.Context()); err == nil {
		t.Error("Start() on a used address error = nil, want an error")
	}
}

// logBuffer is a log writer a test reads while run writes to it. started is closed once
// it holds the start log of run.
type logBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	started chan struct{}
	closed  bool
}

func newLogBuffer() *logBuffer { return &logBuffer{started: make(chan struct{})} }

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	if !b.closed && bytes.Contains(b.buf.Bytes(), []byte(`msg="manager started"`)) {
		b.closed = true
		close(b.started)
	}
	return n, err
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// runUntilStarted calls run, ends its context once logs shows that the server started,
// and returns the exit code.
func runUntilStarted(t *testing.T, logs *logBuffer, run func(context.Context) int) int {
	t.Helper()
	done := cancelOnStart(t, logs, run)
	select {
	case code := <-done:
		return code
	case <-time.After(10 * time.Second):
		t.Fatalf("run did not return after the context ended:\n%s", logs)
		return 0
	}
}

// cancelOnStart calls run in a goroutine and ends its context when it returns, which is
// once the server started. It fails the test when run returns before that.
func cancelOnStart(t *testing.T, logs *logBuffer, run func(context.Context) int) <-chan int {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- run(ctx) }()

	select {
	case <-logs.started:
	case code := <-done:
		t.Fatalf("run returned %d before the server started:\n%s", code, logs)
	case <-time.After(time.Minute):
		t.Fatalf("the server did not start within a minute:\n%s", logs)
	}
	return done
}

// TestMainReturnsOnContextCancel ends the context of a started server and checks that
// Run returns with exit code 0.
func TestMainReturnsOnContextCancel(t *testing.T) {
	t.Parallel()
	args := []string{"-listen", "127.0.0.1:0", "-postgres-url", databaseURL(t)}
	stderr := newLogBuffer()
	code := runUntilStarted(t, stderr, func(ctx context.Context) int {
		return app.Run(ctx, args, func(string) string { return "" }, stderr)
	})
	if code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr)
	}
}

func TestMainReadsEnvironment(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"BACKEND_AI_MANAGER_LISTEN_ADDR": "127.0.0.1:0",
		"BACKEND_AI_POSTGRES_URL":        databaseURL(t),
	}
	stderr := newLogBuffer()
	code := runUntilStarted(t, stderr, func(ctx context.Context) int {
		return app.Run(ctx, nil, func(k string) string { return env[k] }, stderr)
	})
	if code != 0 {
		t.Errorf("exit code = %d, want 0 (stderr: %s)", code, stderr)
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

func TestStartFailsWithoutTheGlobalEntity(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	if _, err := pool.Exec(t.Context(), `DELETE FROM virtual_entities WHERE entity_type IN ('global', 'scheduling_profile', 'retention_policy', 'metric_preset')`); err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), completedAt(t, dbtest.URL(t, pool)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Stop(t.Context()) }()
	if err := s.Start(t.Context()); err == nil {
		t.Fatal("Start() without the global node error = nil, want an error")
	}
}

func TestNodeWait(t *testing.T) {
	t.Parallel()
	c := completedAt(t, unreachableURL)
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(t.Context()) })
	if got := app.NodeWait(s); got != 2*time.Millisecond {
		t.Errorf("default node wait = %s, want 2ms", got)
	}
	c, err = app.Options{Postgres: db.Options{URL: unreachableURL}, NodeWait: 7 * time.Millisecond}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s2, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s2.Stop(t.Context()) })
	if got := app.NodeWait(s2); got != 7*time.Millisecond {
		t.Errorf("node wait = %s, want 7ms", got)
	}
	o, err := app.ParseOptions([]string{"-node-wait", "9ms"})
	if err != nil || o.NodeWait != 9*time.Millisecond {
		t.Errorf("flag = %+v, %v", o, err)
	}
}

func TestTrustedOrigins(t *testing.T) {
	t.Parallel()
	pg := db.Options{URL: unreachableURL}
	if _, err := (app.Options{Postgres: pg, TrustedOrigins: []string{"https://webui.example.com"}}).Complete(); err != nil {
		t.Errorf("Complete() with a trusted origin: %v", err)
	}
	for _, o := range []string{"*", "https://webui.example.com/app", "webui.example.com"} {
		if _, err := (app.Options{Postgres: pg, TrustedOrigins: []string{o}}).Complete(); err == nil {
			t.Errorf("Complete() accepted %q", o)
		}
	}
	got, err := app.ParseOptions([]string{"-trusted-origin", "https://a.example.com,https://b.example.com,http://localhost:8080"})
	if err != nil || len(got.TrustedOrigins) != 3 {
		t.Errorf("flags = %+v, %v", got, err)
	}
}
