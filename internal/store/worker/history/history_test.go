package workerhistory_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/worker"
	workerhistory "github.com/lablup/backend.ai/internal/store/worker/history"
)

type row struct {
	from, to, phase, code, actor string
	attempts                     int
}

func rows(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) []row {
	t.Helper()
	rs, err := pool.Query(t.Context(), `SELECT coalesce(from_state, ''), to_state, coalesce(phase, ''), coalesce(error_code, ''),
		coalesce(actor_type, ''), attempts FROM transition_history WHERE target_id = $1 AND result = 'failure' ORDER BY created_at, id`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.from, &r.to, &r.phase, &r.code, &r.actor, &r.attempts); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rs.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func newStore(t *testing.T) (*workerhistory.Store, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	s, err := workerhistory.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func purge(id uuid.UUID, code string) worker.FailureRecord {
	return worker.FailureRecord{
		Target:  entity.RuntimeID{Type: "domain", UUID: id},
		Failure: worker.Failure{State: "purging", Phase: "purge", Code: code, Message: "projects remain"},
	}
}

func TestNewRejectsANilPool(t *testing.T) {
	if _, err := workerhistory.New(nil); err == nil {
		t.Error("a nil pool was accepted")
	}
}

func TestRecordFailuresKeepTheStateOfTheAttempt(t *testing.T) {
	s, pool := newStore(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	id := uuid.Must(uuid.NewV7())
	for range 2 {
		if err := s.RecordFailures(ctx, []worker.FailureRecord{purge(id, "children_remain")}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RecordFailures(ctx, []worker.FailureRecord{purge(id, "gone")}); err != nil {
		t.Fatal(err)
	}
	got := rows(t, pool, id)
	want := []row{
		{from: "purging", to: "purging", phase: "purge", code: "children_remain", actor: "worker", attempts: 2},
		{from: "purging", to: "purging", phase: "purge", code: "gone", actor: "worker", attempts: 1},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
}

func TestRecordFailuresWithoutAnActorWritesNothing(t *testing.T) {
	s, pool := newStore(t)
	id := uuid.Must(uuid.NewV7())
	if err := s.RecordFailures(t.Context(), []worker.FailureRecord{purge(id, "children_remain")}); err == nil {
		t.Fatal("recorded without an actor")
	}
	if got := rows(t, pool, id); len(got) != 0 {
		t.Fatalf("rows = %+v, want none", got)
	}
}

func TestRecordFailuresWritesEveryTarget(t *testing.T) {
	s, pool := newStore(t)
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if err := s.RecordFailures(ctx, []worker.FailureRecord{purge(a, "children_remain"), purge(b, "children_remain")}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{a, b} {
		if got := rows(t, pool, id); len(got) != 1 || got[0].attempts != 1 {
			t.Errorf("rows of %s = %+v, want one row", id, got)
		}
	}
}
