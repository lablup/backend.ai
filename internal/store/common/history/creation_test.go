package history_test

import (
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

// A state change with no From is the first state of a created entity: a NULL from_state.
func TestRecordStateWithNoFromIsTheFirstState(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	ctx := requestctx.WithActor(t.Context(), requestctx.UserActor(requestctx.ActorUser{ID: user}, requestctx.ActorUser{ID: user}))
	err := db.InTx(ctx, pool, func(tx pgx.Tx) error {
		return history.New().RecordState(ctx, tx, history.StateChange{Target: target, To: lifecycle.StateReady})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(t, pool, target.UUID)
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	r := got[0]
	if r.category != "state" || r.from != nil || r.to != "ready" || r.actorType == nil || *r.actorType != "user" || r.actorID == nil || *r.actorID != user.UUID() {
		t.Errorf("row = %+v, want state NULL -> ready by the user", r)
	}
}
