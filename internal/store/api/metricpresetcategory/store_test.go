package metricpresetcategorystore_test

import (
	"errors"
	"testing"

	metricpresetcategorystore "github.com/lablup/backend.ai/internal/store/api/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	desc := "the web client"
	created, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "web", Description: &desc})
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
	updated, err := e.store.Update(e.admin, created.ID, metricpresetcategory.UpdateInput{Name: patch.Set("webui"), Description: patch.Null[string]()})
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
}

func TestNameConflict(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "cli"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "cli"}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
	other, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "cli2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, other.ID, metricpresetcategory.UpdateInput{Name: patch.Set("cli")}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("an update to a taken name = %v, want Conflict", err)
	}
}

// Every signed-in user reads a category; only a superadmin writes one.
func TestUserReadsAndIsRefusedAWrite(t *testing.T) {
	e := newEnv(t)
	seen, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: "seen"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.store.Get(e.user, seen.ID); err != nil || got.ID != seen.ID {
		t.Fatalf("Get by a user = %+v, %v", got, err)
	}
	if res, err := e.store.PublicSearch(e.user, metricpresetcategory.SearchInput{}); err != nil || len(res.Items) != 1 {
		t.Fatalf("PublicSearch by a user = %+v, %v", res, err)
	}
	if _, err := e.store.Purge(e.user, seen.ID); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("purge by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Create(e.user, metricpresetcategory.CreateInput{Name: "x"}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, metricpresetcategory.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
}

func TestSearchAndBulk(t *testing.T) {
	e := newEnv(t)
	var ids = make(map[string]metricpresetcategory.MetricPresetCategory)
	for _, n := range []string{"a", "b", "c"} {
		v, err := e.store.Create(e.admin, metricpresetcategory.CreateInput{Name: n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v
	}
	eq := "b"
	res, err := e.store.PublicSearch(e.admin, metricpresetcategory.SearchInput{Filter: metricpresetcategory.Filter{Name: stringEq(eq)}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "b" {
		t.Fatalf("PublicSearch = %+v, %v", res, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []metricpresetcategoryID{ids["a"].ID, ids["c"].ID, ids["a"].ID})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a repeated id = %+v, %v, want InvalidInput", purged, err)
	}
	purged, err = e.store.PartialBulkPurge(e.admin, []metricpresetcategoryID{ids["a"].ID, ids["c"].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
	again, err := e.store.PartialBulkPurge(e.admin, []metricpresetcategoryID{ids["a"].ID})
	if err != nil || len(again.Failed) != 1 || !errors.Is(again.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("purge of a purged row = %+v, %v", again, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := metricpresetcategorystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
