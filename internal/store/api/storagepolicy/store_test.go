package storagepolicystore_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagepolicystore "github.com/lablup/backend.ai/internal/store/api/storagepolicy"
)

func ptr[T any](v T) *T { return &v }

func stringEq(s string) *query.StringFilter { return &query.StringFilter{Equals: &s} }

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, storagepolicy.CreateInput{
		Name: "gold", MaxVfolderCount: ptr(10), MaxQuotaScopeSize: ptr(int64(1 << 40)),
		Permissions: []storagepolicy.Permission{storagepolicy.PermissionCreateVFolder, storagepolicy.PermissionMountInSession},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "gold" || created.MaxVfolderCount == nil || *created.MaxVfolderCount != 10 ||
		created.MaxQuotaScopeSize == nil || *created.MaxQuotaScopeSize != 1<<40 || len(created.Permissions) != 2 {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID || len(got.Permissions) != 2 {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.store.Update(e.admin, created.ID, storagepolicy.UpdateInput{
		MaxVfolderCount: patch.Null[int](), MaxQuotaScopeSize: patch.Set(int64(5)),
		Permissions: []storagepolicy.Permission{storagepolicy.PermissionDownloadFile},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.MaxVfolderCount != nil || updated.MaxQuotaScopeSize == nil || *updated.MaxQuotaScopeSize != 5 ||
		len(updated.Permissions) != 1 || updated.Permissions[0] != storagepolicy.PermissionDownloadFile {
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
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM virtual_entities WHERE entity_type = 'storage_policy' AND entity_id = $1`, created.ID.UUID()).Scan(&nodes); err != nil || nodes != 0 {
		t.Fatalf("graph node after the purge: %d, %v", nodes, err)
	}
}

func TestNameConflict(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "p"}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a taken name = %v, want Conflict", err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, storagepolicy.CreateInput{Name: "x"}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, storagepolicy.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
}

func TestPurgeOfAUsedPolicyIsAConflict(t *testing.T) {
	e := newEnv(t)
	used, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "used"})
	if err != nil {
		t.Fatal(err)
	}
	var groupID uuid.UUID
	ctx := t.Context()
	if err := e.pool.QueryRow(ctx, `INSERT INTO storage_groups (name) VALUES ('g') RETURNING id`).Scan(&groupID); err != nil {
		t.Fatal(err)
	}
	var domainID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d', 'ready') RETURNING id`).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO domain_storage_group_assignments (domain_id, storage_group_id, storage_policy_id) VALUES ($1, $2, $3)`, domainID, groupID, used.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, used.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of a used policy = %v, want Conflict", err)
	}
	if _, err := e.store.Get(e.admin, used.ID); err != nil {
		t.Fatalf("the policy stays after the refused purge: %v", err)
	}
	part, err := e.store.PartialBulkPurge(e.admin, []entity.StoragePolicyID{used.ID})
	if err != nil || len(part.Failed) != 1 || !errors.Is(part.Failed[0].Err, errcode.Conflict) {
		t.Fatalf("PartialBulkPurge = %+v, %v", part, err)
	}
}

func TestSearchAggregateAndBulk(t *testing.T) {
	e := newEnv(t)
	ids := map[string]storagepolicy.StoragePolicy{}
	for _, n := range []string{"a", "b", "c"} {
		v, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: n})
		if err != nil {
			t.Fatal(err)
		}
		ids[n] = v
	}
	res, err := e.store.GlobalSearch(e.admin, storagepolicy.SearchInput{Filter: storagepolicy.Filter{Name: stringEq("b")}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "b" {
		t.Fatalf("GlobalSearch = %+v, %v", res, err)
	}
	agg, err := e.store.GlobalAggregate(e.admin, storagepolicy.AggregateInput{})
	if err != nil || agg.Total.Count < 3 {
		t.Fatalf("GlobalAggregate = %+v, %v", agg, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.StoragePolicyID{ids["a"].ID, ids["c"].ID, ids["a"].ID})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a repeated id = %+v, %v, want InvalidInput", purged, err)
	}
	purged, err = e.store.PartialBulkPurge(e.admin, []entity.StoragePolicyID{ids["a"].ID, ids["c"].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestScopedSearchReadsThePoliciesOfAScope(t *testing.T) {
	e := newEnv(t)
	used, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "of-the-domain"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "of-nobody"}); err != nil {
		t.Fatal(err)
	}
	var domainID uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state, storage_policy_id) VALUES ('d', 'ready', $1) RETURNING id`, used.ID.UUID()).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	domain := entity.NewID[entity.DomainKind](domainID).Runtime()
	res, err := e.store.ScopedSearch(e.admin, []entity.RuntimeID{domain}, storagepolicy.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != used.ID {
		t.Fatalf("ScopedSearch = %+v, %v", res, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := storagepolicystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// Setting a default mark moves it: the former holder loses it in the same update, and the user
// default and the project default move on their own.
func TestUpdateMovesTheDefaultMarks(t *testing.T) {
	e := newEnv(t)
	a, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, a.ID, storagepolicy.UpdateInput{IsUserDefault: patch.Set(true), IsProjectDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Update(e.admin, b.ID, storagepolicy.UpdateInput{IsUserDefault: patch.Set(true)})
	if err != nil || !got.IsUserDefault || got.IsProjectDefault {
		t.Fatalf("b = %+v, %v", got, err)
	}
	was, err := e.store.Get(e.admin, a.ID)
	if err != nil || was.IsUserDefault || !was.IsProjectDefault {
		t.Fatalf("a = %+v, %v, want only the project default", was, err)
	}
}

// A default mark is set by a superadmin, not by a bulk update, and not to null or false.
func TestUpdateDefaultMarkIsGuarded(t *testing.T) {
	e := newEnv(t)
	p, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "guarded"})
	if err != nil {
		t.Fatal(err)
	}
	in := storagepolicy.UpdateInput{IsUserDefault: patch.Set(true)}
	if _, err := e.store.Update(e.user, p.ID, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("update by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Update(e.admin, p.ID, storagepolicy.UpdateInput{IsUserDefault: patch.Null[bool]()}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("null = %v, want InvalidInput", err)
	}
	for _, off := range []storagepolicy.UpdateInput{{IsUserDefault: patch.Set(false)}, {IsProjectDefault: patch.Set(false)}} {
		if _, err := e.store.Update(e.admin, p.ID, off); !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("false = %v, want InvalidInput", err)
		}
	}
	if _, err := e.store.PartialBulkUpdate(e.admin, []storagepolicy.UpdateItem{{ID: p.ID, Input: in}}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("bulk update = %v, want InvalidInput", err)
	}
}

// The policy that is the user default or the project default cannot be purged.
func TestPurgeRefusesADefaultPolicy(t *testing.T) {
	e := newEnv(t)
	p, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "to-keep"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, p.ID, storagepolicy.UpdateInput{IsProjectDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, p.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("purge of the default = %v, want Conflict", err)
	}
	other, err := e.store.Create(e.admin, storagepolicy.CreateInput{Name: "other"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, other.ID, storagepolicy.UpdateInput{IsProjectDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, p.ID); err != nil {
		t.Fatalf("purge after the default moved = %v", err)
	}
}
