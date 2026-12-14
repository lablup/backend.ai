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

// record writes c as the worker in a transaction of its own.
func record(t *testing.T, pool *pgxpool.Pool, c history.Changes) error {
	t.Helper()
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	return dbtest.InTx(t, pool, func(tx pgx.Tx) error { return history.New().Record(ctx, tx, c) })
}

// recordFailure writes f and returns the attempts of the latest row of its target.
func recordFailure(t *testing.T, pool *pgxpool.Pool, f history.Failure) int {
	t.Helper()
	if err := record(t, pool, history.Changes{Failures: []history.Failure{f}}); err != nil {
		t.Fatal(err)
	}
	rows := failureRows(t, pool, f.Target.UUID)
	return rows[len(rows)-1].attempts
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
		err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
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

func TestRecordChangesAndFailuresOfManyTargets(t *testing.T) {
	pool := dbtest.New(t)
	newTarget := func() entity.RuntimeID { return entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())} }
	repeated, fresh, changed := newTarget(), newTarget(), newTarget()
	recordFailure(t, pool, purgeFailure(repeated, "busy", "first"))

	err := record(t, pool, history.Changes{
		States:   []history.StateChange{{Target: changed, From: lifecycle.StateDeleted, To: lifecycle.StatePurging}},
		Failures: []history.Failure{purgeFailure(repeated, "busy", "second"), purgeFailure(fresh, "busy", "")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows := failureRows(t, pool, repeated.UUID); len(rows) != 1 || rows[0].attempts != 2 || *rows[0].msg != "second" {
		t.Errorf("repeated target rows = %+v, want one row with attempts 2", rows)
	}
	if rows := failureRows(t, pool, fresh.UUID); len(rows) != 1 || rows[0].attempts != 1 || rows[0].msg != nil {
		t.Errorf("fresh target rows = %+v, want one row with attempts 1 and no message", rows)
	}
	if rows := failureRows(t, pool, changed.UUID); len(rows) != 1 || rows[0].result != "success" || *rows[0].from != "deleted" {
		t.Errorf("changed target rows = %+v, want one success row", rows)
	}
}

func TestRecordRejectsATargetTwice(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	cases := map[string]history.Changes{
		"two failures": {Failures: []history.Failure{purgeFailure(target, "busy", ""), purgeFailure(target, "gone", "")}},
		"a change and a failure": {
			States:   []history.StateChange{{Target: target, From: lifecycle.StateDeleted, To: lifecycle.StatePurging}},
			Failures: []history.Failure{purgeFailure(target, "busy", "")},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			wantCode(t, record(t, pool, c), "domain_update_internal")
			if rows := failureRows(t, pool, target.UUID); len(rows) != 0 {
				t.Errorf("rows = %+v, want none", rows)
			}
		})
	}
}

func TestRecordNothingWritesNoRow(t *testing.T) {
	pool := dbtest.New(t)
	if err := dbtest.InTx(t, pool, func(tx pgx.Tx) error { return history.New().Record(t.Context(), tx, history.Changes{}) }); err != nil {
		t.Fatalf("Record of no change = %v, want nil", err)
	}
}

func TestRecordMergesAFailureWithNoCodeAndNoFrom(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	f := history.Failure{Target: target, To: lifecycle.StatePurging, Phase: "purge", Message: "first"}
	recordFailure(t, pool, f)
	f.Message = "second"
	if got := recordFailure(t, pool, f); got != 2 {
		t.Fatalf("attempts = %d, want 2", got)
	}
	rows := failureRows(t, pool, target.UUID)
	if len(rows) != 1 || rows[0].errorCode != nil || rows[0].from != nil || *rows[0].msg != "second" {
		t.Fatalf("rows = %+v, want one row with no code and no from_state", rows)
	}
}
