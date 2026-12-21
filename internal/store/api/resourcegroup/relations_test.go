package resourcegroupstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// roleGrant is a role of a scope that holds the permission on every entity of the type. A zero
// ScopeID is the global scope.
type roleGrant struct {
	ScopeType entity.Type
	ScopeID   uuid.UUID
	On        entity.Type
	Perm      rbac.Permission
}

// userWithRole returns the context of the user, who is not the superadmin, with the role.
func (e *env) userWithRole(t *testing.T, userID uuid.UUID, g roleGrant) context.Context {
	t.Helper()
	ctx := t.Context()
	scopeType, scopeID := g.ScopeType, g.ScopeID
	if scopeID == uuid.Nil {
		singletons, err := rbacstore.LoadSingletons(ctx, e.pool)
		if err != nil {
			t.Fatal(err)
		}
		scopeType, scopeID = singletons.Global.Type, singletons.Global.UUID
	}
	var role uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(scopeType), scopeID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, string(g.On), int16(g.Perm)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, userID, role); err != nil {
		t.Fatal(err)
	}
	c := requestctx.WithRequestID(context.Background(), "request-3")
	c = requestctx.WithClientIP(c, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](userID), Role: rbac.User}
	return requestctx.WithActor(c, requestctx.UserActor(u, u))
}

// provision gives each entity its node in the permission graph, as the create of the entity
// does.
func (e *env) provision(t *testing.T, ids ...entity.RuntimeID) {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	for _, id := range ids {
		if err := graph.New().ProvisionGlobal(t.Context(), tx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// addDomain inserts a domain.
func (e *env) addDomain(t *testing.T) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO domains (name, state) VALUES ('d-'||gen_random_uuid()::text, 'ready') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](id)
	e.provision(t, d.Runtime())
	return d
}

// addProject inserts a project of a new domain.
func (e *env) addProject(t *testing.T) entity.ProjectID {
	t.Helper()
	ctx := t.Context()
	domain := e.addDomain(t)
	policy := "pp-" + uuid.Must(uuid.NewV7()).String()
	if _, err := e.pool.Exec(ctx, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'p-'||gen_random_uuid()::text, 'general', 'ready', '{}', '{}', $2) RETURNING id`, domain.UUID(), policy).Scan(&id); err != nil {
		t.Fatal(err)
	}
	p := entity.NewID[entity.ProjectKind](id)
	e.provision(t, p.Runtime())
	return p
}

// addUserID inserts a user and returns its id.
func (e *env) addUserID(t *testing.T) entity.UserID {
	t.Helper()
	domain, user := e.addUser(t)
	u := entity.NewID[entity.UserKind](user)
	e.provision(t, entity.NewID[entity.DomainKind](domain).Runtime(), u.Runtime())
	return u
}

func domainPair(d entity.DomainID, rg resourcegroup.ResourceGroup) resourcegroup.DomainRelation {
	return resourcegroup.DomainRelation{ScopeID: d, ResourceGroupID: rg.ID}
}

func (e *env) scoped(t *testing.T, scopes ...resourcegroup.Scope) []resourcegroup.ResourceGroup {
	t.Helper()
	res, err := e.store.ScopedSearch(e.admin, scopes, resourcegroup.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Items
}

func TestLinkMakesTheGroupVisibleToTheScopedSearch(t *testing.T) {
	e := newEnv(t)
	linked, other := e.create(t, "linked"), e.create(t, "other")
	d := e.addDomain(t)
	if got := e.scoped(t, resourcegroup.DomainScope(d)); len(got) != 0 {
		t.Fatalf("before the link: %+v", got)
	}
	if _, err := e.store.Domains().Link(e.admin, domainPair(d, linked)); err != nil {
		t.Fatal(err)
	}
	got := e.scoped(t, resourcegroup.DomainScope(d))
	if len(got) != 1 || got[0].ID != linked.ID {
		t.Fatalf("after the link: %+v, want only %s (not %s)", got, linked.ID, other.ID)
	}
	if _, err := e.store.Domains().Link(e.admin, domainPair(d, linked)); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a second link: %v, want Conflict", err)
	}
	if _, err := e.store.Domains().Unlink(e.admin, domainPair(d, linked)); err != nil {
		t.Fatal(err)
	}
	if got := e.scoped(t, resourcegroup.DomainScope(d)); len(got) != 0 {
		t.Errorf("after the unlink: %+v", got)
	}
	if _, err := e.store.Domains().Unlink(e.admin, domainPair(d, linked)); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a second unlink: %v, want NotFound", err)
	}
}

func TestScopedSearchAddsTheScopesOfEveryKind(t *testing.T) {
	e := newEnv(t)
	a, b, c := e.create(t, "a"), e.create(t, "b"), e.create(t, "c")
	d, p, u := e.addDomain(t), e.addProject(t), e.addUserID(t)
	for _, step := range []error{
		func() error { _, err := e.store.Domains().Link(e.admin, domainPair(d, a)); return err }(),
		func() error {
			_, err := e.store.Projects().Link(e.admin, resourcegroup.ProjectRelation{ScopeID: p, ResourceGroupID: b.ID})
			return err
		}(),
		func() error {
			_, err := e.store.Users().Link(e.admin, resourcegroup.UserRelation{ScopeID: u, ResourceGroupID: c.ID})
			return err
		}(),
	} {
		if step != nil {
			t.Fatal(step)
		}
	}
	got := e.scoped(t, resourcegroup.DomainScope(d), resourcegroup.ProjectScope(p), resourcegroup.UserScope(u))
	if len(got) != 3 {
		t.Errorf("scoped = %+v, want the three groups", got)
	}
	if got := e.scoped(t, resourcegroup.ProjectScope(p)); len(got) != 1 || got[0].ID != b.ID {
		t.Errorf("project scope = %+v", got)
	}
}

func TestLinkNeedsBothEndsToExist(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Domains().Link(e.admin, domainPair(missing, rg)); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a missing domain: %v, want NotFound", err)
	}
	ghost := resourcegroup.DomainRelation{ScopeID: e.addDomain(t), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))}
	if _, err := e.store.Domains().Link(e.admin, ghost); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a missing resource group: %v, want NotFound", err)
	}
}

func TestLinkAndScopedSearchAreDeniedToAUserWithoutPermission(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	d := e.addDomain(t)
	if _, err := e.store.Domains().Link(e.user, domainPair(d, rg)); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("link: %v, want Forbidden", err)
	}
	if _, err := e.store.ScopedSearch(e.user, []resourcegroup.Scope{resourcegroup.DomainScope(d)}, resourcegroup.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("scoped search: %v, want Forbidden", err)
	}
}

func TestListUnderAnswersAnEmptyPageForAScopeWithoutTheBit(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	d := e.addDomain(t)
	if _, err := e.store.Domains().Link(e.admin, domainPair(d, rg)); err != nil {
		t.Fatal(err)
	}
	scope := resourcegroup.DomainScope(d)
	res, err := e.store.ListUnder(e.admin, scope, resourcegroup.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != rg.ID {
		t.Fatalf("ListUnder as a superadmin = %+v, %v, want the linked group", res, err)
	}
	if _, err := e.store.ScopedSearch(e.user, []resourcegroup.Scope{scope}, resourcegroup.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("ScopedSearch without the bit: %v, want Forbidden", err)
	}
	res, err = e.store.ListUnder(e.user, scope, resourcegroup.SearchInput{})
	if err != nil || len(res.Items) != 0 || res.Total != 0 {
		t.Fatalf("ListUnder without the bit = %+v, %v, want an empty page", res, err)
	}
	holder := e.userWithRole(t, e.addUserID(t).UUID(), roleGrant{ScopeType: entity.DomainKind{}.Type(), ScopeID: d.UUID(), On: entity.ResourceGroupKind{}.Type(), Perm: rbac.PermissionRead})
	res, err = e.store.ListUnder(holder, scope, resourcegroup.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != rg.ID {
		t.Fatalf("ListUnder as a holder of READ in the domain = %+v, %v, want the linked group", res, err)
	}
}

func TestPartialBulkLinkAnswersEachPair(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	d := e.addDomain(t)
	missing := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	res, err := e.store.Domains().PartialBulkLink(e.admin, []resourcegroup.DomainRelation{domainPair(d, rg), domainPair(missing, rg)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("link: %+v", res)
	}
	got, err := e.store.Domains().BulkGet(e.admin, []resourcegroup.DomainRelation{domainPair(d, rg), domainPair(missing, rg)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Successes) != 1 || len(got.Failed) != 1 {
		t.Errorf("bulk get: %+v", got)
	}
	res, err = e.store.Domains().PartialBulkUnlink(e.admin, []resourcegroup.DomainRelation{domainPair(d, rg), domainPair(missing, rg)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Errorf("unlink: %+v", res)
	}
}

func TestRelationSearchAndList(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	empty := e.create(t, "empty")
	d1, d2 := e.addDomain(t), e.addDomain(t)
	for _, d := range []entity.DomainID{d1, d2} {
		if _, err := e.store.Domains().Link(e.admin, domainPair(d, rg)); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.store.Domains().GlobalSearch(e.admin, resourcegroup.RelationSearchInput[entity.DomainKind]{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total < 2 {
		t.Errorf("search total = %d, want at least 2", res.Total)
	}
	lists, err := e.store.Domains().List(e.admin, resourcegroup.RelationListInput[entity.DomainKind]{ResourceGroups: []entity.ResourceGroupID{rg.ID, empty.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(lists.Successes) != 2 || len(lists.Successes[0].Page.Items) != 2 || len(lists.Successes[1].Page.Items) != 0 {
		t.Errorf("lists = %+v", lists)
	}
	if _, err := e.store.Domains().GlobalSearch(e.user, resourcegroup.RelationSearchInput[entity.DomainKind]{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("search by a user: %v, want Forbidden", err)
	}
}

// addStorageVolume inserts a storage volume with its backend.
func (e *env) addStorageVolume(t *testing.T) entity.StorageVolumeID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `WITH bt AS (INSERT INTO storage_backend_types (name) VALUES ('bt-'||gen_random_uuid()::text) RETURNING id),
		sb AS (INSERT INTO storage_backends (name, storage_backend_type_id) SELECT 'sb-'||gen_random_uuid()::text, bt.id FROM bt RETURNING id)
		INSERT INTO storage_volumes (name, storage_backend_id) SELECT 'sv-'||left(gen_random_uuid()::text, 8), sb.id FROM sb RETURNING id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.StorageVolumeKind](id)
}

func TestStorageVolumeRelation(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	v1, v2 := e.addStorageVolume(t), e.addStorageVolume(t)
	vs := e.store.StorageVolumes()
	yes := true
	pair := func(v entity.StorageVolumeID) resourcegroup.StorageVolumePair {
		return resourcegroup.StorageVolumePair{ResourceGroupID: rg.ID, StorageVolumeID: v}
	}
	first, err := vs.Link(e.admin, resourcegroup.StorageVolumeLinkInput{StorageVolumePair: pair(v1), IsDefault: &yes})
	if err != nil {
		t.Fatal(err)
	}
	if !first.Enabled || !first.IsDefault {
		t.Errorf("link = %+v", first)
	}
	if _, err := vs.Link(e.admin, resourcegroup.StorageVolumeLinkInput{StorageVolumePair: pair(v1)}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a second link: %v, want Conflict", err)
	}
	if _, err := vs.Link(e.admin, resourcegroup.StorageVolumeLinkInput{StorageVolumePair: pair(v2), IsDefault: &yes}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a second default: %v, want Conflict", err)
	}
	if _, err := vs.Link(e.admin, resourcegroup.StorageVolumeLinkInput{StorageVolumePair: pair(v2)}); err != nil {
		t.Fatal(err)
	}
	if _, err := vs.Update(e.admin, resourcegroup.StorageVolumeUpdateInput{StorageVolumePair: pair(v2), IsDefault: &yes}); !errors.Is(err, errcode.Conflict) {
		t.Errorf("an update to a second default: %v, want Conflict", err)
	}
	off, err := vs.Disable(e.admin, pair(v1))
	if err != nil || off.Enabled {
		t.Fatalf("disable: %+v, %v", off, err)
	}
	on, err := vs.Enable(e.admin, pair(v1))
	if err != nil || !on.Enabled {
		t.Fatalf("enable: %+v, %v", on, err)
	}
	lists, err := vs.List(e.admin, resourcegroup.StorageVolumeListInput{ResourceGroups: []entity.ResourceGroupID{rg.ID}})
	if err != nil || len(lists.Successes) != 1 || len(lists.Successes[0].Page.Items) != 2 {
		t.Errorf("list: %+v, %v", lists, err)
	}
	if _, err := vs.Unlink(e.admin, pair(v1)); err != nil {
		t.Fatal(err)
	}
	if _, err := vs.Unlink(e.admin, pair(v1)); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a second unlink: %v, want NotFound", err)
	}
	missing := resourcegroup.StorageVolumePair{ResourceGroupID: rg.ID, StorageVolumeID: entity.NewID[entity.StorageVolumeKind](uuid.Must(uuid.NewV7()))}
	if _, err := vs.Link(e.admin, resourcegroup.StorageVolumeLinkInput{StorageVolumePair: missing}); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a missing volume: %v, want NotFound", err)
	}
}

// addPolicy inserts a resource policy and a session profile and returns their ids.
func (e *env) addPolicy(t *testing.T) (entity.ResourcePolicyID, entity.SessionProfileID) {
	t.Helper()
	var policy, profile uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id`).Scan(&policy); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO session_profiles (name) VALUES (gen_random_uuid()::text) RETURNING id`).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ResourcePolicyKind](policy), entity.NewID[entity.SessionProfileKind](profile)
}

func TestReplaceAssignmentsReplacesTheListAndDoesNotShowTheGroup(t *testing.T) {
	e := newEnv(t)
	rg1, rg2 := e.create(t, "rg1"), e.create(t, "rg2")
	d := e.addDomain(t)
	policy, profile := e.addPolicy(t)
	as := e.store.DomainAssignments()
	got, err := as.Replace(e.admin, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d, Items: []resourcegroup.AssignmentItem{
		{ResourceGroupID: rg1.ID, ResourcePolicyID: &policy},
		{ResourceGroupID: rg2.ID, SessionProfileID: &profile},
	}})
	if err != nil || len(got) != 2 {
		t.Fatalf("replace: %+v, %v", got, err)
	}
	if shown := e.scoped(t, resourcegroup.DomainScope(d)); len(shown) != 0 {
		t.Errorf("an assignment made groups visible: %+v", shown)
	}
	got, err = as.Replace(e.admin, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d, Items: []resourcegroup.AssignmentItem{
		{ResourceGroupID: rg1.ID, ResourcePolicyID: &policy, SessionProfileID: &profile},
	}})
	if err != nil || len(got) != 1 {
		t.Fatalf("second replace: %+v, %v", got, err)
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM domain_resource_group_assignments WHERE domain_id = $1`, d.UUID()).Scan(&n); err != nil || n != 1 {
		t.Errorf("rows = %d, %v, want 1", n, err)
	}
	if got, err = as.Replace(e.admin, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d}); err != nil || len(got) != 0 {
		t.Errorf("an empty replace: %+v, %v", got, err)
	}
}

func TestReplaceAssignmentsErrors(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	d := e.addDomain(t)
	policy, _ := e.addPolicy(t)
	as := e.store.DomainAssignments()
	item := resourcegroup.AssignmentItem{ResourceGroupID: rg.ID, ResourcePolicyID: &policy}
	if _, err := as.Replace(e.user, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d, Items: []resourcegroup.AssignmentItem{item}}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a user without the permission: %v, want Forbidden", err)
	}
	unknown := entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7()))
	for name, in := range map[string]resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{
		"a missing domain":         {ScopeID: entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7())), Items: []resourcegroup.AssignmentItem{item}},
		"a missing resource group": {ScopeID: d, Items: []resourcegroup.AssignmentItem{{ResourceGroupID: entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7())), ResourcePolicyID: &policy}}},
		"a missing policy":         {ScopeID: d, Items: []resourcegroup.AssignmentItem{{ResourceGroupID: rg.ID, ResourcePolicyID: &unknown}}},
	} {
		if _, err := as.Replace(e.admin, in); !errors.Is(err, errcode.NotFound) {
			t.Errorf("%s: %v, want NotFound", name, err)
		}
	}
	if _, err := as.Replace(e.admin, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d, Items: []resourcegroup.AssignmentItem{{ResourceGroupID: rg.ID}}}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an item with neither: %v, want InvalidInput", err)
	}
}

// A user that is not the superadmin and reads the resource groups of its domain sees the group
// linked to the domain. An assignment to the user does not make another group visible.
func TestUserOfTheDomainReadsTheLinkedGroupAndAnAssignmentShowsNone(t *testing.T) {
	e := newEnv(t)
	linked, other := e.create(t, "linked"), e.create(t, "other")
	domainID, userID := e.addUser(t)
	d := entity.NewID[entity.DomainKind](domainID)
	u := entity.NewID[entity.UserKind](userID)
	e.provision(t, d.Runtime(), u.Runtime())
	user := e.userWithRole(t, userID, roleGrant{ScopeType: entity.DomainKind{}.Type(), ScopeID: domainID, On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	if _, err := e.store.Domains().Link(e.admin, domainPair(d, linked)); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.ScopedSearch(user, []resourcegroup.Scope{resourcegroup.DomainScope(d)}, resourcegroup.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != linked.ID {
		t.Fatalf("the user of the domain: %+v, %v, want only %s (not %s)", res.Items, err, linked.ID, other.ID)
	}
	policy, _ := e.addPolicy(t)
	if _, err := e.store.UserAssignments().Replace(e.admin, resourcegroup.ReplaceAssignmentsInput[entity.UserKind]{ScopeID: u, Items: []resourcegroup.AssignmentItem{
		{ResourceGroupID: other.ID, ResourcePolicyID: &policy},
	}}); err != nil {
		t.Fatal(err)
	}
	userScoped := e.userWithRole(t, userID, roleGrant{ScopeType: entity.UserKind{}.Type(), ScopeID: userID, On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	res, err = e.store.ScopedSearch(userScoped, []resourcegroup.Scope{resourcegroup.UserScope(u)}, resourcegroup.SearchInput{})
	if err != nil || len(res.Items) != 0 {
		t.Errorf("after the assignment: %+v, %v, want none", res.Items, err)
	}
}

// A role with the update bit of the resource policy type on the global singleton replaces the
// assignments that name a resource policy only. A session profile needs the superadmin.
func TestReplaceWithASessionProfileNeedsTheSuperadmin(t *testing.T) {
	e := newEnv(t)
	rg := e.create(t, "rg")
	d := e.addDomain(t)
	_, userID := e.addUser(t)
	user := e.userWithRole(t, userID, roleGrant{On: entity.ResourcePolicyKind{}.Type(), Perm: rbac.PermissionUpdate})
	policy, profile := e.addPolicy(t)
	as := e.store.DomainAssignments()
	in := func(item resourcegroup.AssignmentItem) resourcegroup.ReplaceAssignmentsInput[entity.DomainKind] {
		return resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d, Items: []resourcegroup.AssignmentItem{item}}
	}
	if got, err := as.Replace(user, in(resourcegroup.AssignmentItem{ResourceGroupID: rg.ID, ResourcePolicyID: &policy})); err != nil || len(got) != 1 {
		t.Errorf("a policy only: %+v, %v, want one assignment", got, err)
	}
	if _, err := as.Replace(user, in(resourcegroup.AssignmentItem{ResourceGroupID: rg.ID, SessionProfileID: &profile})); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a session profile: %v, want Forbidden", err)
	}
	if _, err := as.Replace(user, in(resourcegroup.AssignmentItem{ResourceGroupID: rg.ID, ResourcePolicyID: &policy, SessionProfileID: &profile})); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a policy and a session profile: %v, want Forbidden", err)
	}
	if got, err := as.Replace(e.admin, in(resourcegroup.AssignmentItem{ResourceGroupID: rg.ID, SessionProfileID: &profile})); err != nil || len(got) != 1 {
		t.Errorf("the superadmin with a session profile: %+v, %v, want one assignment", got, err)
	}
}

// Concurrent replaces of one scope run one after another: each leaves the list of its own items.
func TestConcurrentReplacesOfAScopeAreSerialized(t *testing.T) {
	e := newEnv(t)
	rg1, rg2 := e.create(t, "rg1"), e.create(t, "rg2")
	d := e.addDomain(t)
	policy, _ := e.addPolicy(t)
	as := e.store.DomainAssignments()
	errs := make(chan error, 2)
	for _, rg := range []resourcegroup.ResourceGroup{rg1, rg2} {
		go func() {
			_, err := as.Replace(e.admin, resourcegroup.ReplaceAssignmentsInput[entity.DomainKind]{ScopeID: d, Items: []resourcegroup.AssignmentItem{{ResourceGroupID: rg.ID, ResourcePolicyID: &policy}}})
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("a concurrent replace: %v", err)
		}
	}
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM domain_resource_group_assignments WHERE domain_id = $1`, d.UUID()).Scan(&n); err != nil || n != 1 {
		t.Errorf("rows = %d, %v, want 1", n, err)
	}
}
