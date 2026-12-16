package storagegroupstore_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagegroupstore "github.com/lablup/backend.ai/internal/store/api/storagegroup"
)

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "fast"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.Name != "fast" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.store.Update(e.admin, created.ID, storagegroup.UpdateInput{Name: patch.Set("faster")})
	if err != nil || updated.Name != "faster" {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

func TestNameConflictAndUserRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
	if _, err := e.store.Create(e.user, storagegroup.CreateInput{Name: "x"}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

func TestSearchAggregateAndBulk(t *testing.T) {
	e := newEnv(t)
	ids := map[string]storagegroup.StorageGroup{}
	for _, n := range []string{"a", "b", "c"} {
		v, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v
	}
	res, err := e.store.GlobalSearch(e.admin, storagegroup.SearchInput{Filter: storagegroup.Filter{Name: stringEq("b")}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "b" {
		t.Fatalf("GlobalSearch = %+v, %v", res, err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, storagegroup.AggregateInput{})
	if err != nil || agg.Total.Count < 3 {
		t.Fatalf("GlobalAggregate = %+v, %v", agg, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.StorageGroupID{ids["a"].ID, ids["c"].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

// domainWithNode inserts a domain and its graph node, as the domain store does.
func domainWithNode(t *testing.T, e *env, name string) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('domain', $1)`, id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.DomainKind](id)
}

// policyWithNode inserts a storage policy and its graph node, as the storage policy store does.
func policyWithNode(t *testing.T, e *env, name string) entity.StoragePolicyID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO storage_policies (name) VALUES ($1) RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ('storage_policy', $1)`, id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.StoragePolicyKind](id)
}

func TestReplaceAssignments(t *testing.T) {
	e := newEnv(t)
	domain := domainWithNode(t, e, "d")
	group, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g2"})
	if err != nil {
		t.Fatal(err)
	}
	policy := policyWithNode(t, e, "p")
	got, err := e.store.ReplaceDomainAssignments(e.admin, domain, []storagegroup.AssignmentInput{
		{StorageGroupID: group.ID, StoragePolicyID: &policy},
		{StorageGroupID: other.ID, StoragePolicyID: &policy},
	})
	if err != nil || len(got) != 2 {
		t.Fatalf("first replace = %+v, %v", got, err)
	}
	got, err = e.store.ReplaceDomainAssignments(e.admin, domain, []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &policy}})
	if err != nil || len(got) != 1 || got[0].StorageGroupID != group.ID || got[0].DomainID != domain || got[0].StoragePolicyID == nil || *got[0].StoragePolicyID != policy {
		t.Fatalf("second replace = %+v, %v, want the one assignment", got, err)
	}
	var rows int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM domain_storage_group_assignments WHERE domain_id = $1`, domain.UUID()).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("assignment rows = %d, %v", rows, err)
	}
	if _, err := e.store.Purge(e.admin, group.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of an assigned group = %v, want Conflict", err)
	}
	cleared, err := e.store.ReplaceDomainAssignments(e.admin, domain, nil)
	if err != nil || len(cleared) != 0 {
		t.Fatalf("an empty replace = %+v, %v", cleared, err)
	}
}

func TestReplaceAssignmentsFailures(t *testing.T) {
	e := newEnv(t)
	domain := domainWithNode(t, e, "d")
	group, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"})
	if err != nil {
		t.Fatal(err)
	}
	missingPolicy := entity.NewID[entity.StoragePolicyKind](uuid.Must(uuid.NewV7()))
	item := storagegroup.AssignmentInput{StorageGroupID: group.ID, StoragePolicyID: &missingPolicy}
	if _, err := e.store.ReplaceDomainAssignments(e.user, domain, []storagegroup.AssignmentInput{item}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("replace by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.ReplaceDomainAssignments(e.admin, domain, []storagegroup.AssignmentInput{item}); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("a missing policy = %v, want NotFound", err)
	}
	missingDomain := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.ReplaceDomainAssignments(e.admin, missingDomain, nil); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("a missing domain = %v, want NotFound", err)
	}
	twice := []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &missingPolicy}, {StorageGroupID: group.ID, StoragePolicyID: &missingPolicy}}
	if _, err := e.store.ReplaceDomainAssignments(e.admin, domain, twice); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a group twice = %v, want InvalidInput", err)
	}
	if _, err := e.store.ReplaceDomainAssignments(e.admin, domain, []storagegroup.AssignmentInput{{StorageGroupID: group.ID}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an item with no policy and no profile = %v, want InvalidInput", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := storagegroupstore.SpecOf(e.store)
	byName := maps.Clone(orders)
	delete(byName, storagegroup.OrderCreatedAt) // created_at has no index yet
	searchtest.CheckOrderIndexes(t, e.pool, spec, byName)
}
