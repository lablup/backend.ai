package storageprofilestore_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storageprofilestore "github.com/lablup/backend.ai/internal/store/api/storageprofile"
)

func ptr[T any](v T) *T { return &v }

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: "fast", DefaultMountPermission: ptr(storageprofile.MountReadOnly)})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "fast" || created.DefaultMountPermission == nil || *created.DefaultMountPermission != storageprofile.MountReadOnly || created.DefaultStorageVolumeID != nil {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.store.Update(e.admin, created.ID, storageprofile.UpdateInput{
		Name: patch.Set("faster"), DefaultMountPermission: patch.Null[storageprofile.MountPermission](),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "faster" || updated.DefaultMountPermission != nil {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
	var nodes int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_type = 'storage_profile' AND entity_id = $1`, created.ID.UUID()).Scan(&nodes); err != nil || nodes != 0 {
		t.Fatalf("graph node after the purge: %d, %v", nodes, err)
	}
}

func TestNameConflict(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: "p"}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, storageprofile.CreateInput{Name: "x"}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

func TestPurgeOfAUsedProfileIsAConflict(t *testing.T) {
	e := newEnv(t)
	used, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: "used"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO domains (name, state, storage_profile_id) VALUES ('d', 'ready', $1)`, used.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, used.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of a used profile = %v, want Conflict", err)
	}
}

func TestSearchAggregateAndBulk(t *testing.T) {
	e := newEnv(t)
	ids := map[string]storageprofile.StorageProfile{}
	for _, n := range []string{"a", "b", "c"} {
		v, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v
	}
	res, err := e.store.GlobalSearch(e.admin, storageprofile.SearchInput{Filter: storageprofile.Filter{Name: stringEq("b")}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "b" {
		t.Fatalf("GlobalSearch = %+v, %v", res, err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, storageprofile.AggregateInput{})
	if err != nil || agg.Total.Count < 3 {
		t.Fatalf("GlobalAggregate = %+v, %v", agg, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.StorageProfileID{ids["a"].ID, ids["c"].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestScopedSearchReadsTheProfilesOfAScope(t *testing.T) {
	e := newEnv(t)
	used, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: "of-the-domain"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, storageprofile.CreateInput{Name: "of-nobody"}); err != nil {
		t.Fatal(err)
	}
	var domainID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state, storage_profile_id) VALUES ('d', 'ready', $1) RETURNING id`, used.ID.UUID()).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	domain := entity.NewID[entity.DomainKind](domainID).Runtime()
	res, err := e.store.ScopedSearch(e.admin, []entity.RuntimeID{domain}, storageprofile.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != used.ID {
		t.Fatalf("ScopedSearch = %+v, %v", res, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := storageprofilestore.SpecOf(e.store)
	byName := maps.Clone(orders)
	delete(byName, storageprofile.OrderCreatedAt) // created_at has no index yet
	searchtest.CheckOrderIndexes(t, e.pool, spec, byName)
}
