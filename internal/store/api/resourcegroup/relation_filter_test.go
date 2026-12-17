package resourcegroupstore_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
	resourcegroupstore "github.com/lablup/backend.ai/internal/store/api/resourcegroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func relationSQL(t *testing.T, f resourcegroup.Filter) (string, error) {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.ResourceGroups, Entity: resourcegroup.Type(), ID: schema.ResourceGroupsID, CreatedAt: schema.ResourceGroupsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{
		Columns: []schema.AnyCol{schema.ResourceGroupsID}, Where: resourcegroupstore.FilterCond(f),
	})
	return st.SQL, err
}

func TestFilterReadsTheRelationsOfAResourceGroup(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	byID := &query.UUIDFilter{Equals: &id}
	tests := []struct {
		name   string
		filter resourcegroup.Filter
		want   string
	}{
		{"domains", resourcegroup.Filter{Domains: &query.Relation[resourcegroup.RelationFilter[entity.DomainKind]]{
			Some: &resourcegroup.RelationFilter[entity.DomainKind]{ScopeID: byID}}}, "domain_resource_group_relations"},
		{"projects", resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{
			Some: &resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: byID}}}, "project_resource_group_relations"},
		{"users", resourcegroup.Filter{Users: &query.Relation[resourcegroup.RelationFilter[entity.UserKind]]{
			None: &resourcegroup.RelationFilter[entity.UserKind]{ScopeID: byID}}}, "user_resource_group_relations"},
		{"sessions", resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(true)}}, "sessions"},
		{"deployments", resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{
			Some: &resourcegroup.DeploymentFilter{Name: &query.StringFilter{Contains: new("web")}}}}, "deployments"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sql, err := relationSQL(t, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sql, "EXISTS") || !strings.Contains(sql, tt.want) {
				t.Errorf("sql = %s, want an EXISTS on %s", sql, tt.want)
			}
		})
	}
}

func TestFilterRelationNeedsACondition(t *testing.T) {
	_, err := relationSQL(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Some: &resourcegroup.SessionFilter{}}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an empty some: %v, want invalid input", err)
	}
	_, err = relationSQL(t, resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no mode: %v, want invalid input", err)
	}
}

func (e *env) searchIDs(t *testing.T, f resourcegroup.Filter) []entity.ResourceGroupID {
	t.Helper()
	res, err := e.store.GlobalSearch(e.admin, resourcegroup.SearchInput{Filter: f})
	if err != nil {
		t.Fatalf("GlobalSearch() = %v", err)
	}
	out := make([]entity.ResourceGroupID, len(res.Items))
	for i, rg := range res.Items {
		out[i] = rg.ID
	}
	return out
}

// A filter on the projects keeps the resource groups the project is related to.
func TestSearchFiltersByTheProjectsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	linked, other := e.create(t, "linked"), e.create(t, "other")
	p := e.addProject(t)
	if _, err := e.store.Projects().Link(e.admin, resourcegroup.ProjectRelation{ScopeID: p, ResourceGroupID: linked.ID}); err != nil {
		t.Fatal(err)
	}
	id := p.UUID()
	got := e.searchIDs(t, resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{
		Some: &resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: &query.UUIDFilter{Equals: &id}},
	}})
	if len(got) != 1 || got[0] != linked.ID {
		t.Errorf("projects some = %v, want only %v", got, linked.ID)
	}
	got = e.searchIDs(t, resourcegroup.Filter{Projects: &query.Relation[resourcegroup.RelationFilter[entity.ProjectKind]]{
		None: &resourcegroup.RelationFilter[entity.ProjectKind]{ScopeID: &query.UUIDFilter{Equals: &id}},
	}})
	if len(got) != 1 || got[0] != other.ID {
		t.Errorf("projects none = %v, want only %v", got, other.ID)
	}
}

// A filter on the sessions keeps the resource groups that have a session.
func TestSearchFiltersBySessionsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	busy, idle := e.create(t, "busy"), e.create(t, "idle")
	e.sessionIn(t, sessionSeed{"s1", 0, busy, e.addProject(t)})
	got := e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(true)}})
	if len(got) != 1 || got[0] != busy.ID {
		t.Errorf("sessions exists = %v, want only %v", got, busy.ID)
	}
	got = e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(false)}})
	if len(got) != 1 || got[0] != idle.ID {
		t.Errorf("sessions not exists = %v, want only %v", got, idle.ID)
	}
	got = e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{
		Some: &resourcegroup.SessionFilter{Name: &query.StringFilter{Equals: new("s1")}},
	}})
	if len(got) != 1 || got[0] != busy.ID {
		t.Errorf("sessions some = %v, want only %v", got, busy.ID)
	}
}

// deploymentIn inserts a deployment of the project in the resource group and puts it in the
// permission graph under the project.
func (e *env) deploymentIn(t *testing.T, name string, group resourcegroup.ResourceGroup, project entity.ProjectID) entity.DeploymentID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `INSERT INTO deployments
			(id, name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, desired_replica_count, open_to_public, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'ready', 'ready', now(), 1, 1, false, now())`,
			id, name, uuid.Must(uuid.NewV7()), project.UUID(), group.ID.UUID(), uuid.Must(uuid.NewV7())); err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.DeploymentKind](id).Runtime(), []entity.RuntimeID{project.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.DeploymentKind](id)
}

func sessionRel(f resourcegroup.SessionFilter) *query.Relation[resourcegroup.SessionFilter] {
	return &query.Relation[resourcegroup.SessionFilter]{Every: &f}
}

func named(n string) resourcegroup.SessionFilter {
	return resourcegroup.SessionFilter{Name: &query.StringFilter{Equals: &n}}
}

// every holds for a group with no session, and for a group whose sessions all match; none
// holds when no session matches.
func TestSearchEveryAndNoneOfTheSessionsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	empty, allMatch, mixed := e.create(t, "empty"), e.create(t, "all-match"), e.create(t, "mixed")
	p := e.addProject(t)
	e.sessionIn(t, sessionSeed{"s1", 0, allMatch, p})
	e.sessionIn(t, sessionSeed{"s1", 0, mixed, p})
	e.sessionIn(t, sessionSeed{"s2", 0, mixed, p})
	got := e.searchIDs(t, resourcegroup.Filter{Sessions: sessionRel(named("s1"))})
	if len(got) != 2 || !slices.Contains(got, empty.ID) || !slices.Contains(got, allMatch.ID) {
		t.Errorf("sessions every s1 = %v, want the empty and the all-match group", got)
	}
	none := named("s2")
	got = e.searchIDs(t, resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{None: &none}})
	if len(got) != 2 || !slices.Contains(got, empty.ID) || !slices.Contains(got, allMatch.ID) {
		t.Errorf("sessions none s2 = %v, want the empty and the all-match group", got)
	}
}

// The domains, users and deployments filters read the links and the rows of the group.
func TestSearchFiltersByTheDomainsUsersAndDeploymentsOfTheGroup(t *testing.T) {
	e := newEnv(t)
	linked, other := e.create(t, "linked"), e.create(t, "other")
	d, u, p := e.addDomain(t), e.addUserID(t), e.addProject(t)
	if _, err := e.store.Domains().Link(e.admin, resourcegroup.DomainRelation{ScopeID: d, ResourceGroupID: linked.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Users().Link(e.admin, resourcegroup.UserRelation{ScopeID: u, ResourceGroupID: linked.ID}); err != nil {
		t.Fatal(err)
	}
	e.deploymentIn(t, "web", linked, p)
	did, uid := d.UUID(), u.UUID()
	for name, f := range map[string]resourcegroup.Filter{
		"domains": {Domains: &query.Relation[resourcegroup.RelationFilter[entity.DomainKind]]{
			Some: &resourcegroup.RelationFilter[entity.DomainKind]{ScopeID: &query.UUIDFilter{Equals: &did}}}},
		"users": {Users: &query.Relation[resourcegroup.RelationFilter[entity.UserKind]]{
			Some: &resourcegroup.RelationFilter[entity.UserKind]{ScopeID: &query.UUIDFilter{Equals: &uid}}}},
		"deployments": {Deployments: &query.Relation[resourcegroup.DeploymentFilter]{
			Some: &resourcegroup.DeploymentFilter{Name: &query.StringFilter{Equals: new("web")}, State: &query.EnumFilter[string]{Equals: new("ready")}}}},
	} {
		if got := e.searchIDs(t, f); len(got) != 1 || got[0] != linked.ID {
			t.Errorf("%s some = %v, want only %v (not %v)", name, got, linked.ID, other.ID)
		}
	}
}

// The scoped search counts the sessions and deployments the user may read only: the session of
// another project does not match `some` or `exists`, and `every` ignores it.
func TestScopedSearchIgnoresTheSessionsTheUserMayNotRead(t *testing.T) {
	e := newEnv(t)
	onlyOther, mine, shared := e.create(t, "only-other"), e.create(t, "mine"), e.create(t, "shared")
	a, b := e.addProject(t), e.addProject(t)
	for _, rg := range []resourcegroup.ResourceGroup{onlyOther, mine, shared} {
		if _, err := e.store.Projects().Link(e.admin, resourcegroup.ProjectRelation{ScopeID: a, ResourceGroupID: rg.ID}); err != nil {
			t.Fatal(err)
		}
	}
	e.sessionIn(t, sessionSeed{"b-only", 0, onlyOther, b})
	e.sessionIn(t, sessionSeed{"a1", 0, mine, a})
	e.sessionIn(t, sessionSeed{"a1", 0, shared, a})
	e.sessionIn(t, sessionSeed{"b1", 0, shared, b})
	e.deploymentIn(t, "b-deploy", onlyOther, b)
	e.deploymentIn(t, "a-deploy", mine, a)
	user := e.addUserID(t)
	project := entity.ProjectKind{}.Type()
	e.userWithRole(t, user.UUID(), roleGrant{ScopeType: project, ScopeID: a.UUID(), On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	e.userWithRole(t, user.UUID(), roleGrant{ScopeType: project, ScopeID: a.UUID(), On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead})
	ctx := e.userWithRole(t, user.UUID(), roleGrant{ScopeType: project, ScopeID: a.UUID(), On: entity.SessionKind{}.Type(), Perm: rbac.PermissionRead})

	search := func(ctx context.Context, f resourcegroup.Filter) []entity.ResourceGroupID {
		t.Helper()
		res, err := e.store.ScopedSearch(ctx, []resourcegroup.Scope{resourcegroup.ProjectScope(a)}, resourcegroup.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]entity.ResourceGroupID, len(res.Items))
		for i, rg := range res.Items {
			out[i] = rg.ID
		}
		return out
	}
	exists := resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(true)}}
	if got := search(ctx, exists); len(got) != 2 || slices.Contains(got, onlyOther.ID) {
		t.Errorf("member, sessions exists = %v, want mine and shared", got)
	}
	if got := search(e.admin, exists); len(got) != 3 {
		t.Errorf("superadmin, sessions exists = %v, want all three", got)
	}
	b1 := resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{Some: &resourcegroup.SessionFilter{Name: &query.StringFilter{Equals: new("b1")}}}}
	if got := search(ctx, b1); len(got) != 0 {
		t.Errorf("member, sessions some b1 = %v, want none: the session is not readable", got)
	}
	if got := search(ctx, resourcegroup.Filter{Sessions: sessionRel(named("a1"))}); len(got) != 3 {
		t.Errorf("member, sessions every a1 = %v, want all three: the other session does not count", got)
	}
	deployments := resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{Exists: new(true)}}
	if got := search(ctx, deployments); len(got) != 1 || got[0] != mine.ID {
		t.Errorf("member, deployments exists = %v, want only %v: the deployment of the other project is not readable", got, mine.ID)
	}
	if got := search(e.admin, deployments); len(got) != 2 || slices.Contains(got, shared.ID) {
		t.Errorf("superadmin, deployments exists = %v, want %v and %v", got, onlyOther.ID, mine.ID)
	}
	nested := resourcegroup.Filter{Or: []resourcegroup.Filter{b1}}
	if got := search(ctx, nested); len(got) != 0 {
		t.Errorf("member, OR of sessions some b1 = %v, want none: the limit holds in a nested filter", got)
	}
	none := named("b1")
	noB1 := resourcegroup.Filter{Sessions: &query.Relation[resourcegroup.SessionFilter]{None: &none}}
	if got := search(ctx, noB1); len(got) != 3 {
		t.Errorf("member, sessions none b1 = %v, want all three: the session b1 is not readable", got)
	}
	if got := search(e.admin, noB1); len(got) != 2 || slices.Contains(got, shared.ID) {
		t.Errorf("superadmin, sessions none b1 = %v, want all but %v", got, shared.ID)
	}
}
