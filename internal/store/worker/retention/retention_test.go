package workerretention

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/store/worker/session/sessiontest"
)

// Of finished sessions, the ones a pending or stopped session depends on are left out.
func TestUnawaitedLeavesOutSessionsOthersWaitFor(t *testing.T) {
	e := sessiontest.New(t, dbtest.New(t))
	add := func(name, state string) uuid.UUID {
		id, _ := e.AddSession(e.GroupA, name)
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `UPDATE sessions SET state = @p2::text,
				terminated_at = CASE WHEN @p2::text IN ('terminated', 'cancelled') THEN now() END WHERE id = @p1`, pgx.NamedArgs{"p1": id, "p2": state})
		})
		return id
	}
	awaitedByPending := add("awaited by pending", "terminated")
	awaitedByStopped := add("awaited by stopped", "terminated")
	awaitedByCancelled := add("awaited by cancelled", "terminated")
	alone := add("alone", "terminated")
	for waiting, dependency := range map[uuid.UUID]uuid.UUID{
		add("pending", "pending"):     awaitedByPending,
		add("stopped", "stopped"):     awaitedByStopped,
		add("cancelled", "cancelled"): awaitedByCancelled,
	} {
		e.Tx(func(tx pgx.Tx) {
			e.Exec(tx, `INSERT INTO session_dependencies (session_id, depends_on) VALUES (@p1, @p2)`, pgx.NamedArgs{"p1": waiting, "p2": dependency})
		})
	}
	store, err := New(e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]entity.SessionID, 0, 4)
	for _, id := range []uuid.UUID{awaitedByPending, awaitedByCancelled, awaitedByStopped, alone} {
		ids = append(ids, entity.NewID[entity.SessionKind](id))
	}
	var got []entity.SessionID
	err = pgx.BeginFunc(t.Context(), e.Pool, func(tx pgx.Tx) error {
		got, err = store.unawaited(t.Context(), tx, ids)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []entity.SessionID{ids[1], ids[3]}; !slices.Equal(got, want) {
		t.Fatalf("unawaited = %v, want %v", got, want)
	}
}
