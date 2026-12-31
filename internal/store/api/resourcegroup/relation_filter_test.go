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
			(id, name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, desired_replica_count, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'ready', 'ready', now(), 1, 1, now())`,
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

// The openToPublic and url filters of the deployments of a group read their ingress frontends.
func TestSearchFiltersByTheIngressFrontendsOfTheDeployments(t *testing.T) {
	e := newEnv(t)
	web, bare := e.create(t, "web"), e.create(t, "bare")
	project := e.addProject(t)
	id := e.deploymentIn(t, "web", web, project)
	e.deploymentIn(t, "orphan", bare, project)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id),
		b AS (INSERT INTO ingress_backends (entity_type, entity_id, ingress_id) SELECT entity_type, entity_id, id FROM i RETURNING ingress_id),
		n AS (SELECT uuid_generate_v7() AS id),
		g AS (SELECT id FROM ingress_gateway_groups WHERE name = 'default-public'),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id)
			SELECT g.id, replace(n.id::text, '-', ''), n.id FROM g, n),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT g.id, 443, n.id FROM g, n)
		INSERT INTO ingress_frontends (id, ingress_id, ingress_gateway_group_id, subdomain, port, url)
		SELECT n.id, b.ingress_id, g.id, replace(n.id::text, '-', ''), 443, 'https://web' FROM b, n, g`, id.UUID())
	for name, f := range map[string]resourcegroup.DeploymentFilter{
		"public":  {OpenToPublic: new(true)},
		"address": {URL: &query.StringFilter{Equals: new("https://web")}},
	} {
		got := e.searchIDs(t, resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{Some: &f}})
		if len(got) != 1 || got[0] != web.ID {
			t.Errorf("%s some = %v, want only %v", name, got, web.ID)
		}
	}
	column := resourcegroup.DeploymentFilter{URL: &query.StringFilter{Equals: new("https://column")}}
	if got := e.searchIDs(t, resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{Some: &column}}); len(got) != 0 {
		t.Errorf("column some = %v, want none", got)
	}

	// The previous public address of a moved frontend counts while the frontend has a URL.
	check := func(when string, public bool) {
		t.Helper()
		for _, open := range []bool{true, false} {
			f := resourcegroup.DeploymentFilter{Name: &query.StringFilter{Equals: new("web")}, OpenToPublic: &open}
			got := e.searchIDs(t, resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{Some: &f}})
			if (len(got) == 1 && got[0] == web.ID) != (open == public) {
				t.Errorf("%s: openToPublic %v = %v", when, open, got)
			}
		}
	}
	exec(`WITH g AS (SELECT id FROM ingress_gateway_groups WHERE name = 'default-authenticated'),
		f AS (SELECT fr.id, fr.subdomain, fr.port FROM ingress_frontends fr JOIN ingress_backends b ON b.ingress_id = fr.ingress_id WHERE b.entity_id = $1),
		s AS (INSERT INTO ingress_frontend_subdomains (ingress_gateway_group_id, subdomain, ingress_frontend_id) SELECT g.id, f.subdomain, f.id FROM g, f),
		p AS (INSERT INTO ingress_frontend_ports (ingress_gateway_group_id, port, ingress_frontend_id) SELECT g.id, f.port, f.id FROM g, f)
		UPDATE ingress_frontends m SET previous_ingress_gateway_group_id = m.ingress_gateway_group_id, previous_subdomain = m.subdomain,
			previous_port = m.port, ingress_gateway_group_id = g.id, state = 'pending'
		FROM g, f WHERE m.id = f.id`, id.UUID())
	check("moved", true)
	exec(`UPDATE ingress_frontends SET url = NULL`)
	check("never applied", false)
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

// relationOf is the filter of one mode of the links of a kind: "some", "none" and "every" take
// the filter on the scope id, "exists" takes exists.
func relationOf[K resourcegroup.ScopeKind](mode string, id *query.UUIDFilter, exists bool) *query.Relation[resourcegroup.RelationFilter[K]] {
	f := &resourcegroup.RelationFilter[K]{ScopeID: id}
	switch mode {
	case "some":
		return &query.Relation[resourcegroup.RelationFilter[K]]{Some: f}
	case "none":
		return &query.Relation[resourcegroup.RelationFilter[K]]{None: f}
	case "every":
		return &query.Relation[resourcegroup.RelationFilter[K]]{Every: f}
	default:
		return &query.Relation[resourcegroup.RelationFilter[K]]{Exists: &exists}
	}
}

func relationOn(kind, mode string, id *query.UUIDFilter, exists bool) resourcegroup.Filter {
	switch kind {
	case "domains":
		return resourcegroup.Filter{Domains: relationOf[entity.DomainKind](mode, id, exists)}
	case "projects":
		return resourcegroup.Filter{Projects: relationOf[entity.ProjectKind](mode, id, exists)}
	default:
		return resourcegroup.Filter{Users: relationOf[entity.UserKind](mode, id, exists)}
	}
}

// relationLinks is a member of a project, the two groups of that project, and the domains,
// projects and users the groups are linked to: the hidden ones to the group "hidden-links", the
// readable ones to the group "shown-links".
type relationLinks struct {
	member           context.Context
	project          entity.ProjectID
	hidden, shown    resourcegroup.ResourceGroup
	unreadable, read map[string]uuid.UUID
}

func newRelationLinks(t *testing.T, e *env) relationLinks {
	t.Helper()
	l := relationLinks{project: e.addProject(t), hidden: e.create(t, "hidden-links"), shown: e.create(t, "shown-links")}
	domain := e.domainOf(t, l.project)
	for _, rg := range []resourcegroup.ResourceGroup{l.hidden, l.shown} {
		e.linkProject(t, l.project, rg)
		e.linkDomain(t, domain, rg)
	}
	link := func(rg resourcegroup.ResourceGroup) map[string]uuid.UUID {
		d, p, u := e.addDomain(t), e.addProject(t), e.addUserID(t)
		e.linkDomain(t, d, rg)
		e.linkProject(t, p, rg)
		if _, err := e.store.Users().Link(e.admin, resourcegroup.UserRelation{ScopeID: u, ResourceGroupID: rg.ID}); err != nil {
			t.Fatal(err)
		}
		return map[string]uuid.UUID{"domains": d.UUID(), "projects": p.UUID(), "users": u.UUID()}
	}
	l.unreadable, l.read = link(l.hidden), link(l.shown)
	_, userID := e.addUser(t)
	project := entity.ProjectKind{}.Type()
	e.userWithRole(t, userID, roleGrant{ScopeType: project, ScopeID: l.project.UUID(), On: resourcegroup.Type(), Perm: rbac.PermissionRead})
	l.member = e.userWithRole(t, userID, roleGrant{ScopeType: project, ScopeID: l.project.UUID(), On: project, Perm: rbac.PermissionRead})
	for kind, typ := range map[string]entity.Type{"domains": entity.DomainKind{}.Type(), "projects": project, "users": entity.UserKind{}.Type()} {
		l.member = e.userWithRole(t, userID, roleGrant{ScopeType: typ, ScopeID: l.read[kind], On: typ, Perm: rbac.PermissionRead})
	}
	return l
}

// The domains, projects and users filters count the targets the user may read only, in nested
// filters and in the list under the project too. The superadmin counts every target.
func TestScopedSearchIgnoresTheLinksTheUserMayNotRead(t *testing.T) {
	e := newEnv(t)
	l := newRelationLinks(t, e)
	searches := map[string]func(context.Context, resourcegroup.Filter) []string{
		"scoped": func(ctx context.Context, f resourcegroup.Filter) []string {
			t.Helper()
			res, err := e.store.ScopedSearch(ctx, []resourcegroup.Scope{resourcegroup.ProjectScope(l.project)}, resourcegroup.SearchInput{Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			return namesOf(res.Items)
		},
		"list under": func(ctx context.Context, f resourcegroup.Filter) []string {
			t.Helper()
			res, err := e.store.ListUnder(ctx, resourcegroup.ProjectScope(l.project), resourcegroup.SearchInput{Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			return namesOf(res.Items)
		},
	}
	// The member reads the project of the scope, so every group has a readable project link.
	existing := map[string]struct{ with, without []string }{
		"domains":  {[]string{"shown-links"}, []string{"hidden-links"}},
		"projects": {[]string{"hidden-links", "shown-links"}, nil},
		"users":    {[]string{"shown-links"}, []string{"hidden-links"}},
	}
	both := []string{"hidden-links", "shown-links"}
	for _, kind := range []string{"domains", "projects", "users"} {
		hidden, shown := l.unreadable[kind], l.read[kind]
		byHidden, byShown := &query.UUIDFilter{Equals: &hidden}, &query.UUIDFilter{Equals: &shown}
		some := relationOn(kind, "some", byHidden, false)
		notHidden := &query.UUIDFilter{NotEquals: &hidden}
		tests := []struct {
			name          string
			filter        resourcegroup.Filter
			member, admin []string
		}{
			{"some unreadable", some, nil, []string{"hidden-links"}},
			{"some readable", relationOn(kind, "some", byShown, false), []string{"shown-links"}, []string{"shown-links"}},
			{"none unreadable", relationOn(kind, "none", byHidden, false), both, []string{"shown-links"}},
			{"or", resourcegroup.Filter{Or: []resourcegroup.Filter{some}}, nil, []string{"hidden-links"}},
			{"not", resourcegroup.Filter{Not: []resourcegroup.Filter{some}}, both, []string{"shown-links"}},
			{"and", resourcegroup.Filter{And: []resourcegroup.Filter{some}}, nil, []string{"hidden-links"}},
			{"every not unreadable", relationOn(kind, "every", notHidden, false), both, []string{"shown-links"}},
			{"exists", relationOn(kind, "exists", nil, true), existing[kind].with, both},
			{"not exists", relationOn(kind, "exists", nil, false), existing[kind].without, nil},
		}
		for _, tt := range tests {
			for via, search := range searches {
				if got := search(l.member, tt.filter); !slices.Equal(got, tt.member) {
					t.Errorf("member, %s, %s %s = %v, want %v", via, kind, tt.name, got, tt.member)
				}
				if got := search(e.admin, tt.filter); !slices.Equal(got, tt.admin) {
					t.Errorf("superadmin, %s, %s %s = %v, want %v", via, kind, tt.name, got, tt.admin)
				}
			}
		}
	}
}

// The usable search of a project limits the links of the filter as the scoped search does.
func TestSearchUsableIgnoresTheLinksTheUserMayNotRead(t *testing.T) {
	e := newEnv(t)
	l := newRelationLinks(t, e)
	for _, kind := range []string{"domains", "projects", "users"} {
		for name, tt := range map[string]struct {
			id            uuid.UUID
			member, admin []string
		}{
			"unreadable": {l.unreadable[kind], nil, []string{"hidden-links"}},
			"readable":   {l.read[kind], []string{"shown-links"}, []string{"shown-links"}},
		} {
			f := relationOn(kind, "some", &query.UUIDFilter{Equals: &tt.id}, false)
			for who, c := range map[string]struct {
				ctx  context.Context
				want []string
			}{"member": {l.member, tt.member}, "superadmin": {e.admin, tt.admin}} {
				res, err := e.store.SearchUsable(c.ctx, l.project, resourcegroup.SearchInput{Filter: f})
				if err != nil {
					t.Fatal(err)
				}
				if got := namesOf(res.Items); !slices.Equal(got, c.want) {
					t.Errorf("%s, %s %s = %v, want %v", who, kind, name, got, c.want)
				}
			}
		}
	}
}

// The usable search of a project does not see the sessions and deployments the user may not
// read.
func TestSearchUsableIgnoresTheSessionsAndDeploymentsTheUserMayNotRead(t *testing.T) {
	e := newEnv(t)
	l := newRelationLinks(t, e)
	other := e.addProject(t)
	e.sessionIn(t, sessionSeed{"other", 0, l.hidden, other})
	e.sessionIn(t, sessionSeed{"mine", 0, l.shown, l.project})
	e.deploymentIn(t, "other-deploy", l.hidden, other)
	e.deploymentIn(t, "my-deploy", l.shown, l.project)
	_, userID := e.addUser(t)
	project := entity.ProjectKind{}.Type()
	grant := func(on entity.Type) context.Context {
		return e.userWithRole(t, userID, roleGrant{ScopeType: project, ScopeID: l.project.UUID(), On: on, Perm: rbac.PermissionRead})
	}
	grant(project)
	grant(entity.SessionKind{}.Type())
	member := grant(entity.DeploymentKind{}.Type())

	for name, f := range map[string]resourcegroup.Filter{
		"sessions":    {Sessions: &query.Relation[resourcegroup.SessionFilter]{Exists: new(true)}},
		"deployments": {Deployments: &query.Relation[resourcegroup.DeploymentFilter]{Exists: new(true)}},
	} {
		for who, c := range map[string]struct {
			ctx  context.Context
			want []string
		}{
			"member":     {member, []string{"shown-links"}},
			"superadmin": {e.admin, []string{"hidden-links", "shown-links"}},
		} {
			res, err := e.store.SearchUsable(c.ctx, l.project, resourcegroup.SearchInput{Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			if got := namesOf(res.Items); !slices.Equal(got, c.want) {
				t.Errorf("%s, %s exists = %v, want %v", who, name, got, c.want)
			}
		}
	}
}

func TestFilterNegationOfADesiredReplicaCountKeepsTheNullRows(t *testing.T) {
	two := int64(2)
	for name, c := range map[string]struct {
		filter query.IntFilter
		null   bool
	}{
		"equals":     {query.IntFilter{Equals: &two}, false},
		"not equals": {query.IntFilter{NotEquals: &two}, true},
	} {
		sql, err := relationSQL(t, resourcegroup.Filter{Deployments: &query.Relation[resourcegroup.DeploymentFilter]{
			Some: &resourcegroup.DeploymentFilter{DesiredReplicaCount: &c.filter},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(sql, `"desired_replica_count" IS NULL OR NOT`); got != c.null {
			t.Errorf("%s: matches NULL = %v, want %v: %s", name, got, c.null, sql)
		}
	}
}
