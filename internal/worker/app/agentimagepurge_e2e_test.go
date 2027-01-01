package app_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/reconcile"
	"github.com/lablup/backend.ai/internal/runtime/fake"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
	"github.com/lablup/backend.ai/internal/worker/routines/agentimagepurge"
)

// insertPurge inserts a pending request with the images, with the foreign key of the agent off
// since the test has no agent row, and returns its id.
func insertPurge(t *testing.T, pool *pgxpool.Pool, names ...string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO agent_image_purges (id, agent_id) VALUES ($1, $2)`, id, uuid.Must(uuid.NewV7())); err != nil {
			return err
		}
		for i, n := range names {
			if _, err := tx.Exec(t.Context(), `INSERT INTO agent_image_purge_images (purge_id, ordinal, name) VALUES ($1, $2, $3)`, id, i, n); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// purgeResult returns the status of the request and the errors of its images in the order of the request.
func purgeResult(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) (string, []string) {
	t.Helper()
	var status string
	if err := pool.QueryRow(t.Context(), `SELECT status FROM agent_image_purges WHERE id = $1`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(t.Context(), `SELECT coalesce(error, '') FROM agent_image_purge_images WHERE purge_id = $1 ORDER BY ordinal`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var errs []string
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		errs = append(errs, e)
	}
	return status, errs
}

// With the real worker store, the fake runtime deletes the images of a pending request and the
// result is in the row.
func TestTheRoutineEndsAPendingRowWithTheAnswerOfTheRuntime(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	st, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	id := insertPurge(t, pool, "img-a", "img-b")
	rt := fake.NewImages()
	rt.Reject("img-b", "in use by a container")
	r, err := agentimagepurge.New(st, rt, reconcile.SystemClock{}, agentimagepurge.Options{CheckInterval: time.Second, Batch: 10, CallTimeout: time.Minute, Expiry: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := r.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	status, errs := purgeResult(t, pool, id)
	if status != "failed" || errs[0] != "" || errs[1] != "in use by a container" || !rt.Deleted("img-a") || rt.Purges("img-a") != 1 {
		t.Fatalf("row = %s %+v, purges of img-a = %d, want failed with the error of img-b and one request", status, errs, rt.Purges("img-a"))
	}
}
