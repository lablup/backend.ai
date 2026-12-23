package resourcepresetstore_test

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourcepresetstore "github.com/lablup/backend.ai/internal/store/api/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func (e *env) slotTypes(t *testing.T) {
	t.Helper()
	for _, name := range []string{"cpu", "mem"} {
		if _, err := e.pool.Exec(t.Context(),
			`INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, name); err != nil {
			t.Fatal(err)
		}
	}
}

func template(name string) resourcepreset.CreateInput {
	return resourcepreset.CreateInput{
		Name:          name,
		ResourceSlots: []resourcepreset.Slot{{Name: "cpu", Quantity: "2"}, {Name: "mem", Quantity: "4"}},
	}
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t)
	created, err := e.store.Create(e.admin, template("small"))
	if err != nil {
		t.Fatal(err)
	}
	if created.ResourceGroupID != nil || len(created.ResourceSlots) != 2 {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID || len(got.ResourceSlots) != 2 {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	name := "small2"
	updated, err := e.store.Update(e.admin, created.ID, resourcepreset.UpdateInput{
		Name:          &name,
		ResourceSlots: patch.Set([]resourcepreset.Slot{{Name: "cpu", Quantity: "8"}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || len(updated.ResourceSlots) != 1 || updated.ResourceSlots[0].Quantity != "8" {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

func TestCreateRefusals(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t)
	if _, err := e.store.Create(e.admin, template("dup")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, template("dup")); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a repeated name = %v, want Conflict", err)
	}
	unknown := template("unknown")
	unknown.ResourceSlots = []resourcepreset.Slot{{Name: "no-such-slot", Quantity: "1"}}
	if _, err := e.store.Create(e.admin, unknown); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown slot = %v, want InvalidInput", err)
	}
	if _, err := e.store.Create(e.user, template("by-user")); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

// A preset of no resource group is returned to a regular user by the public search.
func TestPublicSearchReturnsPresetsOfNoGroup(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t)
	created, err := e.store.Create(e.admin, template("shared"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.store.PublicSearch(e.reader, resourcepreset.SearchInput{Page: query.Page{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != created.ID || len(res.Items[0].ResourceSlots) != 2 {
		t.Fatalf("PublicSearch = %+v", res)
	}
	if _, err := e.store.PublicSearch(e.user, resourcepreset.SearchInput{Page: query.Page{}}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("PublicSearch with no READ = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.reader, resourcepreset.SearchInput{Page: query.Page{}}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("GlobalSearch by a user = %v, want Forbidden", err)
	}
}

func TestPartialBulkUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t)
	a, err := e.store.Create(e.admin, template("a"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, template("b"))
	if err != nil {
		t.Fatal(err)
	}
	name := "b"
	res, err := e.store.PartialBulkUpdate(e.admin, []resourcepreset.UpdateItem{
		{ID: a.ID, Input: resourcepreset.UpdateInput{Name: &name}},
		{ID: b.ID, Input: resourcepreset.UpdateInput{Name: &name}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Fatalf("PartialBulkUpdate = %+v, want one success and one failure", res)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.ResourcePresetID{a.ID, b.ID})
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestAggregateByGroup(t *testing.T) {
	e := newEnv(t)
	e.slotTypes(t)
	for _, n := range []string{"x", "y"} {
		if _, err := e.store.Create(e.admin, template(n)); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.store.GlobalAggregate(e.admin, resourcepreset.AggregateInput{
		GroupBy: []query.Group[resourcepreset.GroupField]{{Field: resourcepreset.GroupResourceGroup}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total.Count != 2 || len(res.Groups) != 1 || res.Groups[0].Keys[0].UUID != nil || res.Groups[0].Values.Count != 2 {
		t.Fatalf("GlobalAggregate = %+v", res)
	}
}

func TestOrderIndexes(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, orders := resourcepresetstore.SpecOf(buildStore(t, pool, rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}
