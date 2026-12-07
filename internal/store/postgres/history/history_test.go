package history_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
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
	if r.targetType != "domain" || r.category != "request" || r.from != nil || r.to != "purged" ||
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
	if r.category != "lifecycle" || r.from == nil || *r.from != "ready" || r.to != "deleted" || r.result != "success" ||
		r.actorType == nil || *r.actorType != "user" || r.actorID == nil || *r.actorID != user.UUID() {
		t.Errorf("row = %+v", r)
	}
}

func TestRecordDesiredStateWithoutAPrincipalHasNoActor(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	err := postgres.InTx(t.Context(), pool, func(tx pgx.Tx) error {
		return history.New().RecordDesiredState(t.Context(), tx, history.DesiredStateChange{Target: target, From: lifecycle.NoRequest, To: lifecycle.DesiredPurged})
	})
	if err != nil {
		t.Fatal(err)
	}
	got := rowsOf(t, pool, target.UUID)
	if len(got) != 1 || got[0].actorType != nil || got[0].actorID != nil {
		t.Errorf("rows = %+v, want one row without an actor", got)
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

func TestListReturnsThePageOfATargetNewestFirst(t *testing.T) {
	pool := dbtest.New(t)
	target := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	other := entity.RuntimeID{Type: "domain", UUID: uuid.Must(uuid.NewV7())}
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	ctx := rbac.WithPrincipal(t.Context(), rbac.Principal{UserID: user, Role: rbac.Superadmin})
	steps := []struct {
		target   entity.RuntimeID
		from, to lifecycle.State
	}{
		{target, lifecycle.StateReady, lifecycle.StateDeleted},
		{other, lifecycle.StateReady, lifecycle.StateDeleted},
		{target, lifecycle.StateDeleted, lifecycle.StateReady},
		{target, lifecycle.StateReady, lifecycle.StateDeleted},
	}
	for _, s := range steps {
		err := postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
			return history.New().RecordState(ctx, tx, history.StateChange{Target: s.target, From: s.from, To: s.to})
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	list := func(page query.Page) (query.Result[lifecycle.HistoryEntry], error) {
		return postgres.InReadTxValue(ctx, pool, func(tx pgx.Tx) (query.Result[lifecycle.HistoryEntry], error) {
			return history.NewReader().List(ctx, tx, target, page)
		})
	}
	all, err := list(query.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 3 || len(all.Items) != 3 || all.HasNext || all.HasPrevious {
		t.Fatalf("all = %+v", all)
	}
	var tos []string
	for _, e := range all.Items {
		tos = append(tos, e.ToState)
	}
	if want := []string{"deleted", "ready", "deleted"}; !slices.Equal(tos, want) {
		t.Errorf("states newest first = %v, want %v", tos, want)
	}
	first := all.Items[0]
	if first.Category != "lifecycle" || first.Result != "success" || first.Attempts != 1 || first.FromState == nil || *first.FromState != "ready" ||
		first.ActorType == nil || *first.ActorType != "user" || first.ActorID == nil || *first.ActorID != user.UUID() || first.ErrorCode != nil || first.Message != nil {
		t.Errorf("entry = %+v", first)
	}

	page, err := list(query.Page{Limit: new(1), Offset: new(1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != all.Items[1].ID || !page.HasNext || !page.HasPrevious || page.Total != 3 {
		t.Errorf("page = %+v", page)
	}

	for name, p := range map[string]query.Page{
		"negative offset": {Offset: new(-1)},
		"limit too large": {Limit: new(lifecycle.MaxHistoryLimit + 1)},
	} {
		if _, err := list(p); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want invalid input", name, err)
		}
	}
}
