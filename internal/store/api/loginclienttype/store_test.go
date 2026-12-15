package loginclienttypestore_test

import (
	"errors"
	"testing"

	loginclienttypestore "github.com/lablup/backend.ai/internal/store/api/loginclienttype"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/loginclienttype"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	desc := "the web client"
	created, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: "web", Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "web" || created.Description == nil || *created.Description != desc {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.store.Update(e.admin, created.ID, loginclienttype.UpdateInput{Name: patch.Set("webui"), Description: patch.Null[string]()})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "webui" || updated.Description != nil || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated = %+v", updated)
	}
	purged, err := e.store.Purge(e.admin, created.ID)
	if err != nil || purged.ID != created.ID {
		t.Fatalf("Purge = %+v, %v", purged, err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
	var nodes int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_type = 'login_client_type' AND entity_id = $1`, created.ID.UUID()).Scan(&nodes); err != nil || nodes != 0 {
		t.Fatalf("graph node after the purge: %d, %v", nodes, err)
	}
}

func TestNameConflict(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: "cli"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: "cli"}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
	other, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: "cli2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, other.ID, loginclienttype.UpdateInput{Name: patch.Set("cli")}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("an update to a taken name = %v, want Conflict", err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, loginclienttype.CreateInput{Name: "x"}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, loginclienttype.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
}

func TestSearchAndBulk(t *testing.T) {
	e := newEnv(t)
	var ids = make(map[string]loginclienttype.LoginClientType)
	for _, n := range []string{"a", "b", "c"} {
		v, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v
	}
	eq := "b"
	res, err := e.store.PublicSearch(e.admin, loginclienttype.SearchInput{Filter: loginclienttype.Filter{Name: stringEq(eq)}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "b" {
		t.Fatalf("PublicSearch = %+v, %v", res, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []loginclienttypeID{ids["a"].ID, ids["c"].ID, ids["a"].ID})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a repeated id = %+v, %v, want InvalidInput", purged, err)
	}
	purged, err = e.store.PartialBulkPurge(e.admin, []loginclienttypeID{ids["a"].ID, ids["c"].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
	again, err := e.store.PartialBulkPurge(e.admin, []loginclienttypeID{ids["a"].ID})
	if err != nil || len(again.Failed) != 1 || !errors.Is(again.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("purge of a purged row = %+v, %v", again, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := loginclienttypestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestNotConditionOnTheDescriptionMatchesTheRowsWithNone(t *testing.T) {
	e := newEnv(t)
	desc := "has a description"
	if _, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: "described", Description: &desc}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, loginclienttype.CreateInput{Name: "bare"}); err != nil {
		t.Fatal(err)
	}
	other := "other"
	res, err := e.store.PublicSearch(e.admin, loginclienttype.SearchInput{Filter: loginclienttype.Filter{
		Description: &query.StringFilter{NotEquals: &other},
	}})
	if err != nil || res.Total != 2 {
		t.Fatalf("a not condition on the description = %+v, %v, want both rows", res, err)
	}
}
