package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/worker/app"
	"github.com/lablup/backend.ai/internal/worker/routines/agentimagepurge"
)

// A worker started with no agent runtime ends a pending image purge request as failed.
func TestAWorkerWithoutAnAgentRuntimeFailsTheImagePurgeRequests(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	c, err := app.Options{
		Postgres: db.Options{URL: dbtest.URL(t, pool)}, Holder: "holder", AgentImagePurgeInterval: 100 * time.Millisecond,
		AcquireDelay: acquireDelay,
	}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	w, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), stopWithin)
		defer cancel()
		if err := w.Stop(ctx); err != nil {
			t.Errorf("stop: %v", err)
		}
	})
	if err := w.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO agent_image_purges (id, agent_id) VALUES ($1, $2)`, id, uuid.Must(uuid.NewV7())); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO agent_image_purge_images (purge_id, ordinal, name) VALUES ($1, 0, 'img:1')`, id)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the end of the request", func() bool {
		var status string
		if err := pool.QueryRow(t.Context(), `SELECT status FROM agent_image_purges WHERE id = $1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status == "failed"
	})
	var msg string
	if err := pool.QueryRow(t.Context(), `SELECT error_message FROM agent_image_purges WHERE id = $1`, id).Scan(&msg); err != nil || msg != agentimagepurge.NoRuntimeMessage {
		t.Fatalf("error_message = %q, %v, want %q", msg, err, agentimagepurge.NoRuntimeMessage)
	}
}
