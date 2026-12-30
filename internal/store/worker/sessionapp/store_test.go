package workersessionapp_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
	workersessionapp "github.com/lablup/backend.ai/internal/store/worker/sessionapp"
)

type env struct {
	*sessiontest.Env
	store           *workersessionapp.Store
	session, kernel uuid.UUID
}

func newEnv(t *testing.T) env {
	t.Helper()
	e := sessiontest.New(t, dbtest.New(t))
	store, err := workersessionapp.New(e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, kernelID := e.AddSession(e.GroupA, "apps")
	return env{Env: e, store: store, session: sessionID, kernel: kernelID}
}

// request records a pending request of the app, age ago.
func (e env) request(app string, age time.Duration) session.AppRequestID {
	e.T.Helper()
	id := uuid.Must(uuid.NewV7())
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `INSERT INTO session_app_requests (id, session_id, kernel_id, app_name, operation, arguments, environ, created_at)
			VALUES (@id, @session, @kernel, @app, 'start', '[{"name":"--port","values":["8080"]}]', '{"TOKEN":"v"}', now() - @age * interval '1 second')`,
			pgx.NamedArgs{"id": id, "session": e.session, "kernel": e.kernel, "app": app, "age": age.Seconds()})
	})
	return entity.NewFieldID[session.AppRequestKind](id)
}

func (e env) claim() (session.AppJob, bool) {
	e.T.Helper()
	job, found, err := e.store.Claim(e.T.Context())
	if err != nil {
		e.T.Fatal(err)
	}
	return job, found
}

func (e env) row(id session.AppRequestID) (status string, reason *string) {
	e.T.Helper()
	err := e.Pool.QueryRow(e.T.Context(), `SELECT status, error_message FROM session_app_requests WHERE id = $1`, id.UUID()).Scan(&status, &reason)
	if err != nil {
		e.T.Fatal(err)
	}
	return status, reason
}

func TestClaimTakesTheOldestRequestOfAnAppWithNoRunningOne(t *testing.T) {
	e := newEnv(t)
	first := e.request("a", time.Minute)
	job, found := e.claim()
	if !found || job.ID != first {
		t.Fatalf("claimed %v %v, want %v", job.ID, found, first)
	}
	if job.Operation != session.AppStart || job.Environ["TOKEN"] != "v" || len(job.Arguments) != 1 || job.Replaced || job.Unreadable {
		t.Errorf("job = %+v", job)
	}
	if status, _ := e.row(first); status != "running" {
		t.Errorf("status = %s, want running", status)
	}
	// The next request of the same app waits; another app does not.
	second := e.request("a", 30*time.Second)
	other := e.request("b", 0)
	if job, found := e.claim(); !found || job.ID != other {
		t.Fatalf("claimed %v, want the other app", job.ID)
	}
	if job, found := e.claim(); found {
		t.Fatalf("claimed %v while its app runs", job.ID)
	}
	if err := e.store.Finish(t.Context(), first, session.AppRequestFailed, "no port"); err != nil {
		t.Fatal(err)
	}
	if status, reason := e.row(first); status != "failed" || reason == nil || *reason != "no port" {
		t.Errorf("row = %s %v", status, reason)
	}
	if job, found := e.claim(); !found || job.ID != second {
		t.Fatalf("claimed %v, want %v", job.ID, second)
	}
}

func TestOnlyARunningRequestIsReadAndEnded(t *testing.T) {
	e := newEnv(t)
	id := e.request("a", 0)
	if err := e.store.Finish(t.Context(), id, session.AppRequestSucceeded, ""); err != nil {
		t.Fatal(err)
	}
	if status, _ := e.row(id); status != "pending" {
		t.Errorf("status = %s, want pending", status)
	}
	if _, found, err := e.store.Get(t.Context(), id); err != nil || found {
		t.Errorf("Get() of a pending request = %v %v", found, err)
	}
	e.claim()
	running, err := e.store.Running(t.Context())
	if err != nil || len(running) != 1 || running[0] != id {
		t.Fatalf("Running() = %v %v", running, err)
	}
	// The time it has been running and the facts of its kernel.
	e.Tx(func(tx pgx.Tx) {
		e.Exec(tx, `UPDATE session_app_requests SET updated_at = now() - interval '1 hour'`, nil)
		e.Exec(tx, `UPDATE kernels SET is_current = false WHERE id = @id`, pgx.NamedArgs{"id": e.kernel})
	})
	job, found, err := e.store.Get(t.Context(), id)
	if err != nil || !found || job.Running < time.Hour || !job.Replaced || job.EnvironmentID != nil {
		t.Fatalf("Get() = %+v %v %v", job, found, err)
	}
}

// The read of the running requests has an index of their rows.
func TestTheRunningRequestsAreReadFromTheirIndex(t *testing.T) {
	tx, err := dbtest.ReadOnly(t).Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `SET LOCAL enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	var plan string
	err = tx.QueryRow(t.Context(), `EXPLAIN (FORMAT JSON) SELECT id FROM session_app_requests WHERE status = 'running' ORDER BY created_at, id`).Scan(&plan)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "ix_session_app_requests_running") {
		t.Errorf("plan = %s", plan)
	}
}

// Two workers that claim at once do not both get a request.
func TestARequestIsClaimedOnce(t *testing.T) {
	e := newEnv(t)
	const requests = 8
	for i := range requests {
		e.request(string(rune('a'+i)), 0)
	}
	claimed := make(chan session.AppRequestID, 2*requests)
	done := make(chan struct{})
	for range 2 {
		go func() {
			defer func() { done <- struct{}{} }()
			for {
				job, found, err := e.store.Claim(t.Context())
				if err != nil {
					t.Error(err)
				}
				if !found {
					return
				}
				claimed <- job.ID
			}
		}()
	}
	<-done
	<-done
	close(claimed)
	seen := map[session.AppRequestID]bool{}
	for id := range claimed {
		if seen[id] {
			t.Errorf("%v was claimed twice", id)
		}
		seen[id] = true
	}
	if len(seen) != requests {
		t.Errorf("claimed %d requests, want %d", len(seen), requests)
	}
}
