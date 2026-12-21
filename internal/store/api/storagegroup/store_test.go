package storagegroupstore_test

import (
	"errors"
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
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// userWithNode inserts a user with its own storage policy and the graph nodes of both, as the
// user store does. It returns the user and the id of its own policy.
func userWithNode(t *testing.T, e *env, name string) (entity.UserID, entity.StoragePolicyID) {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id, own uuid.UUID
	if err := e.pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id),
		u AS (INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
			SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id)
		SELECT u.id, sp.id FROM u, sp`, name, domainID).Scan(&id, &own); err != nil {
		t.Fatal(err)
	}
	for _, n := range []struct {
		typ string
		id  uuid.UUID
	}{{"user", id}, {"storage_policy", own}} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2)`, n.typ, n.id); err != nil {
			t.Fatal(err)
		}
	}
	return entity.NewID[entity.UserKind](id), entity.NewID[entity.StoragePolicyKind](own)
}

// shared reports whether the scope holds a share of the policy.
func shared(t *testing.T, e *env, scope entity.RuntimeID, policy entity.StoragePolicyID) bool {
	t.Helper()
	var n int
	err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_memberships em
		JOIN virtual_entities s ON s.id = em.virtual_entity_id
		JOIN virtual_entities m ON m.id = em.member_entity_id
		WHERE s.entity_type = $1 AND s.entity_id = $2 AND m.entity_type = 'storage_policy' AND m.entity_id = $3`,
		string(scope.Type), scope.UUID, policy.UUID()).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// groupShared reports whether the scope holds a share of the storage group.
func groupShared(t *testing.T, e *env, scope entity.RuntimeID, group entity.StorageGroupID) bool {
	t.Helper()
	var n int
	err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM entity_memberships em
		JOIN virtual_entities s ON s.id = em.virtual_entity_id
		JOIN virtual_entities m ON m.id = em.member_entity_id
		WHERE s.entity_type = $1 AND s.entity_id = $2 AND m.entity_type = 'storage_group' AND m.entity_id = $3 AND em.capped`,
		string(scope.Type), scope.UUID, group.UUID()).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func TestReplaceUserAssignmentsSharesAndRevokes(t *testing.T) {
	e := newEnv(t)
	user, own := userWithNode(t, e, "alice")
	group, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"})
	if err != nil {
		t.Fatal(err)
	}
	first, second := policyWithNode(t, e, "first"), policyWithNode(t, e, "second")
	scope := user.Runtime()
	got, err := e.store.ReplaceUserAssignments(e.admin, user, []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &first}})
	if err != nil || len(got) != 1 || got[0].UserID != user || got[0].StorageGroupID != group.ID {
		t.Fatalf("replace = %+v, %v, want the one assignment", got, err)
	}
	if !shared(t, e, scope, first) {
		t.Fatal("the user holds no share of the assigned policy")
	}
	if !groupShared(t, e, scope, group.ID) {
		t.Fatal("the user holds no share of the assigned storage group")
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &second}}); err != nil {
		t.Fatal(err)
	}
	if shared(t, e, scope, first) {
		t.Fatal("the user still holds the share of the policy that left the assignments")
	}
	if !shared(t, e, scope, second) {
		t.Fatal("the user holds no share of the new policy")
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &own}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, nil); err != nil {
		t.Fatal(err)
	}
	if shared(t, e, scope, second) {
		t.Fatal("an empty replace leaves the share of the old policy")
	}
	if groupShared(t, e, scope, group.ID) {
		t.Fatal("an empty replace leaves the share of the storage group")
	}
}

func TestReplaceUserAssignmentsKeepsTheShareOfTheOwnPolicy(t *testing.T) {
	e := newEnv(t)
	user, own := userWithNode(t, e, "bob")
	group, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped)
		SELECT s.id, m.id, true FROM virtual_entities s, virtual_entities m
		WHERE s.entity_type = 'user' AND s.entity_id = $1 AND m.entity_type = 'storage_policy' AND m.entity_id = $2`, user.UUID(), own.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &own}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, nil); err != nil {
		t.Fatal(err)
	}
	if !shared(t, e, user.Runtime(), own) {
		t.Fatal("the share of the policy the user column names was taken back")
	}
}

func TestReplaceUserAssignmentsIsRefusedToAUser(t *testing.T) {
	e := newEnv(t)
	user, _ := userWithNode(t, e, "carol")
	group, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g"})
	if err != nil {
		t.Fatal(err)
	}
	policy := policyWithNode(t, e, "p")
	item := []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &policy}}
	if _, err := e.store.ReplaceUserAssignments(e.user, user, item); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("replace by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, item); err != nil {
		t.Fatal(err)
	}
	read, err := e.store.UserAssignmentLists(e.admin, []entity.UserID{user})
	if err != nil || len(read.Successes) != 1 || len(read.Successes[0].Items) != 1 || read.Successes[0].Items[0].StorageGroupID != group.ID {
		t.Fatalf("UserAssignmentLists = %+v, %v", read, err)
	}
}

func TestReplaceKeepsTheShareOfAPolicyAnotherGroupStillNames(t *testing.T) {
	e := newEnv(t)
	user, _ := userWithNode(t, e, "dave")
	one, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "one"})
	if err != nil {
		t.Fatal(err)
	}
	two, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "two"})
	if err != nil {
		t.Fatal(err)
	}
	policy := policyWithNode(t, e, "common")
	both := []storagegroup.AssignmentInput{{StorageGroupID: one.ID, StoragePolicyID: &policy}, {StorageGroupID: two.ID, StoragePolicyID: &policy}}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, both); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ReplaceUserAssignments(e.admin, user, both[:1]); err != nil {
		t.Fatal(err)
	}
	if !shared(t, e, user.Runtime(), policy) {
		t.Fatal("the share was taken back while the other group still names the policy")
	}
}

func TestDomainAssignmentLists(t *testing.T) {
	e := newEnv(t)
	with := domainWithNode(t, e, "d-with")
	without := domainWithNode(t, e, "d-without")
	group, err := e.store.Create(e.admin, storagegroup.CreateInput{Name: "g-list"})
	if err != nil {
		t.Fatal(err)
	}
	policy := policyWithNode(t, e, "p-list")
	if _, err := e.store.ReplaceDomainAssignments(e.admin, with, []storagegroup.AssignmentInput{{StorageGroupID: group.ID, StoragePolicyID: &policy}}); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.DomainAssignmentLists(e.admin, []entity.DomainID{with, without})
	if err != nil || len(res.Failed) != 0 || len(res.Successes) != 2 {
		t.Fatalf("lists = %+v, %v, want two successes", res, err)
	}
	for _, l := range res.Successes {
		want := 0
		if l.DomainID == with {
			want = 1
		}
		if len(l.Items) != want {
			t.Fatalf("domain %v has %d assignments, want %d", l.DomainID, len(l.Items), want)
		}
	}
}
