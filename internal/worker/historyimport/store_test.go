package historyimport_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/history"
	workerhistoryimport "github.com/lablup/backend.ai/internal/store/worker/historyimport"
	"github.com/lablup/backend.ai/internal/worker/historyimport"
)

// crashing is the store of the copy that fails the save after the first n.
type crashing struct {
	*workerhistoryimport.Store
	left int
}

func (c *crashing) Save(ctx context.Context, s history.Source, b workerhistoryimport.Batch) error {
	if c.left == 0 {
		return errCrash
	}
	c.left--
	return c.Store.Save(ctx, s, b)
}

func seedSessions(t *testing.T, pool *pgxpool.Pool, session uuid.UUID, n int) {
	t.Helper()
	for i := range n {
		at := time.Now().Add(-time.Duration(i+1) * time.Hour)
		if _, err := pool.Exec(t.Context(),
			`INSERT INTO session_scheduling_history (session_id, phase, from_status, to_status, result, message, attempts, created_at, updated_at)
			 VALUES ($1, 'p', 'PENDING', 'SCHEDULED', 'SUCCESS', '', 1, $2, $2)`, session, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(t.Context(),
		`INSERT INTO session_scheduling_history (session_id, phase, from_status, to_status, result, message, attempts, created_at, updated_at)
		 VALUES ($1, 'p', 'PENDING', 'ERROR', 'SUCCESS', '', 1, now(), now())`, session); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, session uuid.UUID) (total, distinct int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(),
		`SELECT count(*), count(DISTINCT (created_at, id)) FROM transition_history WHERE target_id = $1`, session).Scan(&total, &distinct); err != nil {
		t.Fatal(err)
	}
	return total, distinct
}

// The copy that stops after two batches goes on after them when the worker starts again, and no
// row is copied twice.
func TestTheCopyResumesAfterARestartWithoutRepeatingARow(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workerhistoryimport.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	session := uuid.Must(uuid.NewV7())
	seedSessions(t, pool, session, 25)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := historyimport.Options{Batch: 10}

	first, err := historyimport.New(&crashing{Store: store, left: 2}, opts, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Run(t.Context()); err == nil {
		t.Fatal("the first run did not stop")
	}
	if total, _ := count(t, pool, session); total != 20 {
		t.Fatalf("rows after the crash = %d, want 20", total)
	}
	pos, err := store.Position(t.Context(), history.SourceSession)
	if err != nil || pos.CreatedAt.IsZero() || pos.Completed {
		t.Fatalf("position = %+v, %v", pos, err)
	}

	second, err := historyimport.New(store, opts, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	total, distinct := count(t, pool, session)
	if total != 25 || distinct != 25 {
		t.Errorf("rows = %d, distinct = %d; want 25 and 25", total, distinct)
	}
	pos, _ = store.Position(t.Context(), history.SourceSession)
	if !pos.Completed || pos.Skipped != 1 {
		t.Errorf("position = %+v, want completed with 1 skipped", pos)
	}

	// A run after the copy completed repeats no row.
	if err := second.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if total, _ := count(t, pool, session); total != 25 {
		t.Errorf("rows after a third run = %d, want 25", total)
	}
}

// The rows come back in time order through the history search after the copy.
func TestTheCopiedRowsKeepTheirValues(t *testing.T) {
	pool := dbtest.New(t)
	store, err := workerhistoryimport.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	session := uuid.Must(uuid.NewV7())
	seedSessions(t, pool, session, 3)
	i, err := historyimport.New(store, historyimport.Options{}, slog.New(slog.NewTextHandler(io.Discard, nil)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := i.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(t.Context(), `SELECT target_type, category, from_state, to_state, actor_type, result FROM transition_history WHERE target_id = $1 ORDER BY created_at DESC, id DESC`, session)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var n int
	for rows.Next() {
		var targetType, category, to, actor, result string
		var from *string
		if err := rows.Scan(&targetType, &category, &from, &to, &actor, &result); err != nil {
			t.Fatal(err)
		}
		if targetType != "session" || category != "state" || from == nil || *from != "pending" || to != "preparing" || actor != "worker" || result != "success" {
			t.Errorf("row = %s %s %v %s %s %s", targetType, category, from, to, actor, result)
		}
		n++
	}
	if n != 3 {
		t.Errorf("rows = %d, want 3", n)
	}
}
