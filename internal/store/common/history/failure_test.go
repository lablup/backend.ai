package history_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Code() != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

type failureRow struct {
	result, phase   string
	errorCode, msg  *string
	attempts        int
	actorType, from *string
}

func failureRows(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) []failureRow {
	t.Helper()
	rows, err := pool.Query(t.Context(), `SELECT result, coalesce(phase, ''), error_code, message, attempts, actor_type, from_state
		FROM transition_history WHERE target_id = $1 ORDER BY created_at, id`, id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (failureRow, error) {
		var v failureRow
		err := r.Scan(&v.result, &v.phase, &v.errorCode, &v.msg, &v.attempts, &v.actorType, &v.from)
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func recordFailure(t *testing.T, pool *pgxpool.Pool, f history.Failure) int {
	t.Helper()
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	var attempts int
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		attempts, err = history.New().RecordFailure(ctx, tx, f)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return attempts
}

func purgeFailure(target entity.RuntimeID, code, msg string) history.Failure {
	return history.Failure{Target: target, From: lifecycle.StateDeleted, To: lifecycle.StatePurging, Phase: "teardown", ErrorCode: code, Message: msg}
}

func TestRecordFailure(t *testing.T) {
	t.Run("the first failure is a row with attempts 1", func(t *testing.T) {
		pool := dbtest.New(t)
		target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
		if got := recordFailure(t, pool, purgeFailure(target, "busy", "first")); got != 1 {
			t.Errorf("attempts = %d, want 1", got)
		}
		rows := failureRows(t, pool, target.UUID)
		if len(rows) != 1 || rows[0].result != "failure" || rows[0].phase != "teardown" || *rows[0].errorCode != "busy" ||
			*rows[0].msg != "first" || rows[0].attempts != 1 || *rows[0].actorType != "worker" || *rows[0].from != "deleted" {
			t.Errorf("rows = %+v", rows)
		}
	})
	t.Run("the same failure again raises the attempts of the row and replaces its message", func(t *testing.T) {
		pool := dbtest.New(t)
		target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
		recordFailure(t, pool, purgeFailure(target, "busy", "first"))
		if got := recordFailure(t, pool, purgeFailure(target, "busy", "second")); got != 2 {
			t.Errorf("attempts = %d, want 2", got)
		}
		rows := failureRows(t, pool, target.UUID)
		if len(rows) != 1 || rows[0].attempts != 2 || *rows[0].msg != "second" {
			t.Errorf("rows = %+v, want one row with attempts 2", rows)
		}
	})
	t.Run("another error code, phase or state is a new row", func(t *testing.T) {
		pool := dbtest.New(t)
		target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
		recordFailure(t, pool, purgeFailure(target, "busy", ""))
		other := []history.Failure{
			purgeFailure(target, "gone", ""),
			{Target: target, From: lifecycle.StateDeleted, To: lifecycle.StatePurging, Phase: "delete", ErrorCode: "gone"},
			{Target: target, From: lifecycle.StatePurging, To: lifecycle.StatePurging, Phase: "delete", ErrorCode: "gone"},
		}
		for _, f := range other {
			if got := recordFailure(t, pool, f); got != 1 {
				t.Errorf("attempts = %d, want 1 for %+v", got, f)
			}
		}
		if rows := failureRows(t, pool, target.UUID); len(rows) != 4 {
			t.Errorf("rows = %+v, want four rows", rows)
		}
	})
	t.Run("a success after a failure starts the count again", func(t *testing.T) {
		pool := dbtest.New(t)
		target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
		recordFailure(t, pool, purgeFailure(target, "busy", ""))
		ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
		err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
			return history.New().RecordState(ctx, tx, history.StateChange{Target: target, From: lifecycle.StateDeleted, To: lifecycle.StatePurging})
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := recordFailure(t, pool, purgeFailure(target, "busy", "")); got != 1 {
			t.Errorf("attempts = %d, want 1 after a success", got)
		}
	})
	t.Run("a failure of another target does not count", func(t *testing.T) {
		pool := dbtest.New(t)
		a := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
		b := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
		recordFailure(t, pool, purgeFailure(a, "busy", ""))
		if got := recordFailure(t, pool, purgeFailure(b, "busy", "")); got != 1 {
			t.Errorf("attempts = %d, want 1", got)
		}
	})
}
