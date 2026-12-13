package history_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type row struct {
	targetType, category, to, result string
	from, actorType                  *string
	actorID                          *uuid.UUID
	attempts                         int
}

func rowsOf(t *testing.T, pool interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id uuid.UUID) []row {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT target_type, category, to_state, result, from_state, actor_type, actor_id, attempts
		FROM transition_history WHERE target_id = $1 ORDER BY created_at, id`, id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var v row
		err := r.Scan(&v.targetType, &v.category, &v.to, &v.result, &v.from, &v.actorType, &v.actorID, &v.attempts)
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRecordDesiredStateRecordsTheChangeAndTheUser(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	ctx := requestctx.WithActor(t.Context(), requestctx.UserActor(requestctx.ActorUser{ID: user}, requestctx.ActorUser{ID: user}))

	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return history.New().RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(t, pool, target.UUID)
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	r := got[0]
	if r.targetType != "domain" || r.category != "desired_state" || r.from != nil || r.to != "purged" ||
		r.result != "success" || r.attempts != 1 || r.actorType == nil || *r.actorType != "user" || r.actorID == nil || *r.actorID != user.UUID() {
		t.Errorf("row = %+v", r)
	}
}

func TestRecordStateRecordsTheChangeAndTheUser(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	ctx := requestctx.WithActor(t.Context(), requestctx.UserActor(requestctx.ActorUser{ID: user}, requestctx.ActorUser{ID: user}))

	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return history.New().RecordState(ctx, tx, history.StateChange{Target: target, From: lifecycle.StateReady, To: lifecycle.StateDeleted})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(t, pool, target.UUID)
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	r := got[0]
	if r.category != "state" || r.from == nil || *r.from != "ready" || r.to != "deleted" || r.result != "success" ||
		r.actorType == nil || *r.actorType != "user" || r.actorID == nil || *r.actorID != user.UUID() {
		t.Errorf("row = %+v", r)
	}
}

func TestRecordDesiredStateOfTheWorker(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return history.New().RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(t, pool, target.UUID)
	if len(got) != 1 || got[0].actorType == nil || *got[0].actorType != "worker" || got[0].actorID != nil {
		t.Errorf("rows = %+v, want one row of a worker with no actor id", got)
	}
}

// A context with no actor is an error and writes no row: a write that did not pass an entry
// point is not recorded as the worker.
func TestRecordWithoutAnActorIsAnError(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	records := map[string]func(pgx.Tx) error{
		"desired_state": func(tx pgx.Tx) error {
			return history.New().RecordDesiredState(t.Context(), tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
		},
		"state": func(tx pgx.Tx) error {
			return history.New().RecordState(t.Context(), tx, history.StateChange{Target: target, From: lifecycle.StateReady, To: lifecycle.StateDeleted})
		},
		"failure": func(tx pgx.Tx) error {
			_, err := history.New().RecordFailure(t.Context(), tx, history.Failure{Target: target, From: lifecycle.StateDeleted, To: lifecycle.StatePurging, Phase: "teardown", ErrorCode: "x"})
			return err
		},
	}
	for name, record := range records {
		t.Run(name, func(t *testing.T) {
			err := db.InTx(t.Context(), pool, record)
			wantCode(t, err, "domain_update_internal")
			if got := rowsOf(t, pool, target.UUID); len(got) != 0 {
				t.Errorf("rows = %+v, want none", got)
			}
		})
	}
}

// The row commits with the transaction of the caller and goes with it on a rollback.
func TestRecordDesiredStateFollowsTheTransaction(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	errStop := context.Canceled
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		if err := history.New().RecordDesiredState(ctx, tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged}); err != nil {
			return err
		}
		return errStop
	})
	if err != errStop {
		t.Fatalf("err = %v", err)
	}
	if got := rowsOf(t, pool, target.UUID); len(got) != 0 {
		t.Errorf("rows = %+v, want none after a rollback", got)
	}
}
