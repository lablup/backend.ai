package history_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/postgres"
	"github.com/lablup/backend.ai/internal/store/postgres/history"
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
	ctx := rbac.WithPrincipal(t.Context(), rbac.Principal{UserID: user, Role: rbac.Superadmin})

	err := postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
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
	ctx := rbac.WithPrincipal(t.Context(), rbac.Principal{UserID: user, Role: rbac.Superadmin})

	err := postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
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

func TestRecordDesiredStateWithoutAPrincipalIsAWorker(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	err := postgres.InTx(t.Context(), pool, func(tx pgx.Tx) error {
		return history.New().RecordDesiredState(t.Context(), tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(t, pool, target.UUID)
	if len(got) != 1 || got[0].actorType == nil || *got[0].actorType != "worker" || got[0].actorID != nil {
		t.Errorf("rows = %+v, want one row of a worker with no actor id", got)
	}
}

// The row commits with the transaction of the caller and goes with it on a rollback.
func TestRecordDesiredStateFollowsTheTransaction(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	errStop := context.Canceled
	err := postgres.InTx(t.Context(), pool, func(tx pgx.Tx) error {
		if err := history.New().RecordDesiredState(t.Context(), tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged}); err != nil {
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
