package standard_test

import (
	"context"
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/standard"
)

// catalogRows is nameRows read as a catalog open to every signed-in user.
type catalogRows struct {
	nameRows
	read rbac.Permission
}

func (r catalogRows) Ops() standard.Ops {
	op := func(name string) rbac.Operation {
		return rbac.Operation{EntityType: widgetType, Permission: r.read, ActionName: name, CodeOperation: errcode.Read}
	}
	return standard.Ops{Get: rbac.SingleOp{Operation: op("get_widget")}, BulkGet: rbac.BulkOp{Operation: op("bulk_get_widgets")}}
}

type publicRows struct{ searchRows }

func (publicRows) PublicSearchOp() rbac.Operation {
	return rbac.Operation{EntityType: widgetType, Permission: rbac.PermissionRead, ActionName: "public_search_widgets", CodeOperation: errcode.Search}
}

func TestAUserReadsACatalogWithNoPermission(t *testing.T) {
	e := newEnv(t)
	rows := catalogRows{read: rbac.PermissionRead}
	ids := []widgetID{e.add(t, "a"), e.add(t, "b")}
	missing := newWidgetID()
	ctx := actor(rbac.User)

	got, err := standard.SignedInGet(ctx, e.std, rows, ids[0])
	if err != nil || got != "a" {
		t.Errorf("get = %q, %v, want a", got, err)
	}
	if _, err := standard.SignedInGet(ctx, e.std, rows, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("get of a missing row: error = %v, want NotFound", err)
	}
	res, err := standard.SignedInBulkGet(ctx, e.std, rows, []widgetID{ids[0], missing, ids[1]})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || res.Successes[0] != "a" || res.Successes[1] != "b" {
		t.Errorf("successes = %v, want a and b in order", res.Successes)
	}
	if len(res.Failed) != 1 || res.Failed[0].ID != missing || !errors.Is(res.Failed[0].Err, errcode.NotFound) {
		t.Errorf("failed = %+v, want the missing row as NotFound", res.Failed)
	}
}

func TestASignedInReadRejectsWhatIsNotARead(t *testing.T) {
	e := newEnv(t)
	id := e.add(t, "a")
	read, write := catalogRows{read: rbac.PermissionRead}, catalogRows{read: rbac.PermissionUpdate}

	if _, err := standard.SignedInGet(context.Background(), e.std, read, id); !errors.Is(err, errcode.Unauthorized) {
		t.Errorf("no actor: error = %v, want Unauthorized", err)
	}
	if _, err := standard.SignedInGet(actor(rbac.User), e.std, write, id); err == nil {
		t.Error("get with a write permission: no error")
	}
	if _, err := standard.SignedInBulkGet(actor(rbac.User), e.std, write, []widgetID{id}); err == nil {
		t.Error("bulk get with a write permission: no error")
	}
	if _, err := standard.SignedInBulkGet(actor(rbac.User), e.std, read, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no item: error = %v, want InvalidInput", err)
	}
	if _, err := standard.SignedInBulkGet(actor(rbac.User), e.std, read, []widgetID{id, id}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an item twice: error = %v, want InvalidInput", err)
	}
}

func TestSignedInSearchSearchesTheWholeTableForAUser(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO widgets (id, name, state) VALUES ($1, 'public-a', 'ready')`, newWidgetID().UUID()); err != nil {
		t.Fatal(err)
	}
	rows := publicRows{searchRows{searcher: widgetSearcher(t)}}

	res, err := standard.SignedInSearch(actor(rbac.User), e.std, rows, pageInput{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total < 1 || len(res.Items) == 0 {
		t.Errorf("result = %+v, want the rows of the table", res)
	}
}
