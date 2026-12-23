package resourceslottypestore_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceslottype"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourceslottypestore "github.com/lablup/backend.ai/internal/store/api/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func ptr[T any](v T) *T { return &v }

func input(name string) resourceslottype.CreateInput {
	return resourceslottype.CreateInput{SlotName: name, SlotType: resourceslottype.KindCount}
}

func (e *env) create(t *testing.T, name string) resourceslottype.ResourceSlotType {
	t.Helper()
	v, err := e.store.Create(e.admin, input(name))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	in := input("test.device")
	in.SlotType, in.Required, in.DisplayName, in.Rank = resourceslottype.KindUnique, ptr(true), ptr("Test device"), ptr(5)
	in.NumberFormatBinary, in.NumberFormatRoundLength = ptr(true), ptr(2)
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if created.SlotName != "test.device" || created.SlotType != resourceslottype.KindUnique || !created.Required || !created.Enabled ||
		created.DisplayName != "Test device" || created.Rank != 5 || !created.NumberFormatBinary || created.NumberFormatRoundLength != 2 {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.store.Update(e.admin, created.ID, resourceslottype.UpdateInput{Enabled: ptr(false), Description: ptr("d"), Rank: ptr(9)})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Enabled || updated.Description != "d" || updated.Rank != 9 || updated.DisplayName != "Test device" ||
		updated.SlotName != created.SlotName || updated.SlotType != created.SlotType || !updated.UpdatedAt.After(created.UpdatedAt) {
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
	e.create(t, "dup")
	if _, err := e.store.Create(e.admin, input("dup")); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a repeated slot name = %v, want Conflict", err)
	}
	bad := input("x")
	bad.SlotType = "other"
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an unknown slot type = %v, want InvalidInput", err)
	}
	if _, err := e.store.Create(e.user, input("y")); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

// A row that names the slot type makes its purge a conflict.
func TestPurgeIsConflictWhileInUse(t *testing.T) {
	e := newEnv(t)
	slot := e.create(t, "used")
	var policy entity.ResourcePolicyID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO resource_policies (name, default_for_unspecified) VALUES ('p', 'LIMITED') RETURNING id`).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity) VALUES ($1, $2, 'total', 1)`,
		policy, slot.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, slot.ID); !errors.Is(err, errcode.Conflict) || !strings.Contains(err.Error(), "still uses the resource slot type") {
		t.Fatalf("a purge while a policy names the slot type = %v, want Conflict with the use named", err)
	}
	if _, err := e.store.Get(e.admin, slot.ID); err != nil {
		t.Fatalf("the slot type is gone after the refused purge: %v", err)
	}
}

func TestSearchPublicAndGlobal(t *testing.T) {
	e := newEnv(t)
	for i, name := range []string{"b", "a", "c"} {
		in := input(name)
		in.Rank = ptr(10 - i)
		if _, err := e.store.Create(e.admin, in); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.store.PublicSearch(e.reader, resourceslottype.SearchInput{Filter: resourceslottype.Filter{SlotName: stringEq("a")}})
	if err != nil || len(res.Items) != 1 || res.Items[0].SlotName != "a" {
		t.Fatalf("PublicSearch by a reader = %+v, %v", res, err)
	}
	// The migrations 0073 and 0063 made the slot types cpu, mem and cuda.mem, with the ranks 100, 200 and 300.
	ordered, err := e.store.PublicSearch(e.reader, resourceslottype.SearchInput{
		Order: []query.Order[resourceslottype.OrderField]{{Field: resourceslottype.OrderRank, Direction: query.Asc}},
	})
	if err != nil || len(ordered.Items) != 6 || ordered.Items[0].SlotName != "c" || ordered.Items[2].SlotName != "b" || ordered.Items[5].SlotName != "cuda.mem" {
		t.Fatalf("PublicSearch by rank = %+v, %v", ordered, err)
	}
	if _, err := e.store.PublicSearch(e.user, resourceslottype.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("public search by a user without a role = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, resourceslottype.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
	global, err := e.store.GlobalSearch(e.admin, resourceslottype.SearchInput{Filter: resourceslottype.Filter{
		SlotType: &query.EnumFilter[resourceslottype.Kind]{Equals: ptr(resourceslottype.KindCount)},
	}})
	if err != nil || global.Total != 4 {
		t.Fatalf("GlobalSearch by slot type = %+v, %v", global, err)
	}
}

func TestAggregate(t *testing.T) {
	e := newEnv(t)
	e.create(t, "a")
	in := input("b")
	in.SlotType, in.Enabled = resourceslottype.KindBytes, ptr(false)
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	// The migrations made cpu (count), mem and cuda.mem (bytes): the groups are bytes 3 and count 2.
	res, err := e.store.GlobalAggregate(e.admin, resourceslottype.AggregateInput{
		GroupBy: []query.Group[resourceslottype.GroupField]{{Field: resourceslottype.GroupSlotType}},
		Order:   []query.Order[resourceslottype.AggregatePart]{{Field: resourceslottype.PartCount, Direction: query.Desc}},
	})
	if err != nil || res.Total.Count != 5 || len(res.Groups) != 2 {
		t.Fatalf("GlobalAggregate = %+v, %v", res, err)
	}
	if _, err := e.store.GlobalAggregate(e.user, resourceslottype.AggregateInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("aggregate by a user = %v, want Forbidden", err)
	}
}

func TestBulk(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "a"), e.create(t, "b")
	res, err := e.store.PartialBulkUpdate(e.admin, []resourceslottype.UpdateItem{
		{ID: a.ID, Input: resourceslottype.UpdateInput{Rank: ptr(7)}},
		{ID: b.ID, Input: resourceslottype.UpdateInput{DisplayName: ptr(strings.Repeat("x", 200))}},
	})
	if err != nil {
		t.Fatalf("PartialBulkUpdate = %v", err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 1 || res.Successes[0].Rank != 7 {
		t.Fatalf("PartialBulkUpdate = %+v", res)
	}
	if _, err := e.store.PartialBulkPurge(e.admin, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no id = %v, want InvalidInput", err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.ResourceSlotTypeID{a.ID, b.ID})
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	pool := dbtest.ReadOnly(t)
	spec, all := resourceslottypestore.SpecOf(buildStore(t, pool, rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{})))
	searchtest.CheckOrderIndexes(t, pool, spec, maps.Clone(all))
}
