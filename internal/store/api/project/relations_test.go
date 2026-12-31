package projectstore_test

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func projectSpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Projects, Entity: project.Type(), ID: schema.ProjectsID, CreatedAt: schema.ProjectsCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func deploymentSpec(t *testing.T) *search.Spec {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Deployments, Entity: entity.DeploymentKind{}.Type(), ID: schema.DeploymentsID, CreatedAt: schema.DeploymentsCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

// The relation filters of a project read the tables of the relation, one EXISTS for each link.
func TestRelationFiltersBuildTheirStatements(t *testing.T) {
	email := "a@example.com"
	key := "main"
	yes := true
	for name, c := range map[string]struct {
		filter project.Filter
		want   []string
	}{
		"users some": {
			project.Filter{Users: &query.Relation[project.UserFilter]{Some: &project.UserFilter{Email: &query.StringFilter{Equals: &email}}}},
			[]string{"virtual_entities", "entity_memberships", "users", `"state" = `},
		},
		"users none with the TOTP state": {
			project.Filter{Users: &query.Relation[project.UserFilter]{None: &project.UserFilter{TOTPActivated: &yes}}},
			[]string{"NOT (EXISTS", `"totp_activated"`},
		},
		"domain every": {
			project.Filter{Domain: &query.Relation[project.DomainFilter]{Every: &project.DomainFilter{Name: &query.StringFilter{Equals: &key}}}},
			[]string{"domains"},
		},
		"container registries exists": {
			project.Filter{ContainerRegistries: &query.Relation[project.RegistryFilter]{Exists: &yes}},
			[]string{"project_container_registry_relations"},
		},
		"labels some": {
			project.Filter{Labels: &query.EntityLabelRelationFilter{Some: &query.EntityLabelFilter{Key: &query.StringFilter{Equals: &key}}}},
			[]string{"entity_labels"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, err := projectSpec(t).Statement(search.Query{Where: projectstore.FilterCond(c.filter), Columns: []schema.AnyCol{schema.ProjectsID}})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(st.SQL, w) {
					t.Errorf("statement lacks %q:\n%s", w, st.SQL)
				}
			}
		})
	}
}

// The users a scoped search may read are listed from the projects in its scope, one EXISTS for
// each link, the scope of a resource group included.
func TestUsersOfTheScopeBuildTheirStatement(t *testing.T) {
	group := entity.NewID[entity.ResourceGroupKind](uuid.Must(uuid.NewV7()))
	scope := search.Exists(schema.ProjectResourceGroupRelationsProjectID, search.In(schema.ProjectResourceGroupRelationsResourceGroupID, []entity.ResourceGroupID{group}))
	spec, err := search.NewSpec(search.SpecOptions{Table: schema.Users, Entity: user.Type(), ID: schema.UsersID, CreatedAt: schema.UsersCreatedAt})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{Where: projectstore.UsersOfScopeCond(scope), Columns: []schema.AnyCol{schema.UsersID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"entity_memberships"`, `"project_resource_group_relations"`, `"projects"`} {
		if !strings.Contains(st.SQL, w) {
			t.Errorf("statement lacks %q:\n%s", w, st.SQL)
		}
	}
}

// A relation filter with no condition is invalid input, as in the other searches.
func TestEmptyRelationFilterIsInvalid(t *testing.T) {
	f := project.Filter{Users: &query.Relation[project.UserFilter]{Some: &project.UserFilter{}}}
	if _, err := projectSpec(t).Statement(search.Query{Where: projectstore.FilterCond(f), Columns: []schema.AnyCol{schema.ProjectsID}}); err == nil {
		t.Error("an empty some was accepted")
	}
}

// The deployments of a project take the tags and the replica counts of the deployment search.
func TestProjectDeploymentFilterReadsTheReplicaCounts(t *testing.T) {
	two := int64(2)
	tag := "gpu"
	f := deployment.Filter{
		ReplicaCount:        &query.IntFilter{Equals: &two},
		DesiredReplicaCount: &query.IntFilter{GreaterThan: &two},
		Tags:                &query.StringFilter{Equals: &tag},
	}
	st, err := deploymentSpec(t).Statement(search.Query{Where: projectstore.DeploymentCond(f), Columns: []schema.AnyCol{schema.DeploymentsID}})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"deployments"."replica_count" = `, `"deployments"."desired_replica_count" > `, `"deployments"."tags" &&`} {
		if !strings.Contains(st.SQL, w) {
			t.Errorf("statement lacks %q:\n%s", w, st.SQL)
		}
	}
}

type relationEnv struct {
	pool *pgxpool.Pool
	s    *projectstore.Store
}

func newRelationEnv(t *testing.T) relationEnv {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return relationEnv{pool: pool, s: s}
}

// project inserts a ready project of the domain, with its node in the permission graph owned by
// the domain, and returns its id.
func (e relationEnv) project(t *testing.T, d entity.DomainID) uuid.UUID {
	t.Helper()
	policy := "pp" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, policy); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, 'p-'||$2::text, 'general', 'ready', '{}', '{}', $3) RETURNING id`, d.UUID(), suffix(), policy).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.ProjectKind](id).Runtime(), []entity.RuntimeID{d.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// user inserts a ready user of the domain, with its node in the permission graph, and returns
// its id and its email.
func (e relationEnv) user(t *testing.T, d entity.DomainID) (uuid.UUID, string) {
	t.Helper()
	name := "u" + suffix()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready' FROM rp, sp RETURNING id`, name, d.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	err = pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.UserKind](id).Runtime(), []entity.RuntimeID{d.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id, name + "@example.com"
}

// join makes the user a member of the project through their nodes, which exist already.
func (e relationEnv) join(t *testing.T, projectID, userID uuid.UUID) {
	t.Helper()
	node := func(typ string, id uuid.UUID) uuid.UUID {
		var n uuid.UUID
		err := e.pool.QueryRow(t.Context(), `SELECT id FROM virtual_entities WHERE entity_type = $1 AND entity_id = $2`, typ, id).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	p, u := node("project", projectID), node("user", userID)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $2, false)`, p, u); err != nil {
		t.Fatal(err)
	}
}

// search returns the ids of the projects of the domain that the admin search finds.
func (e relationEnv) search(t *testing.T, d entity.DomainID, f project.Filter) []uuid.UUID {
	t.Helper()
	f.DomainID = &query.UUIDFilter{Equals: ptr(d.UUID())}
	res, err := e.s.GlobalSearch(adminCtx(), project.SearchInput{Filter: f})
	if err != nil {
		t.Fatal(err)
	}
	return projectIDs(res.Items)
}

func projectIDs(items []project.Project) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, p := range items {
		out[i] = p.ID.UUID()
	}
	return out
}

// sameIDs reports whether got and want hold the same ids, in any order.
func sameIDs(got []uuid.UUID, want ...uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	for _, w := range want {
		if !slices.Contains(got, w) {
			return false
		}
	}
	return true
}

func emailIs(email string) *project.UserFilter {
	return &project.UserFilter{Email: &query.StringFilter{Equals: &email}}
}

// adminProjects(filter: {users: {some: {email: ...}}}) returns the projects of that user only.
func TestSearchByTheUsersOfAProject(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	with, without := e.project(t, d), e.project(t, d)
	member, email := e.user(t, d)
	e.join(t, with, member)
	for label, c := range map[string]struct {
		rel  query.Relation[project.UserFilter]
		want []uuid.UUID
	}{
		"some":        {query.Relation[project.UserFilter]{Some: emailIs(email)}, []uuid.UUID{with}},
		"none":        {query.Relation[project.UserFilter]{None: emailIs(email)}, []uuid.UUID{without}},
		"exists true": {query.Relation[project.UserFilter]{Exists: ptr(true)}, []uuid.UUID{with}},
	} {
		rel := c.rel
		if got := e.search(t, d, project.Filter{Users: &rel}); !sameIDs(got, c.want...) {
			t.Errorf("%s: projects %v, want %v", label, got, c.want)
		}
	}
}

// every holds for a project whose users all match and for a project with no user; exists false
// is a project with no user.
func TestUsersEveryAndExistsFalse(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	mixed, matching, empty := e.project(t, d), e.project(t, d), e.project(t, d)
	one, email := e.user(t, d)
	other, _ := e.user(t, d)
	e.join(t, mixed, one)
	e.join(t, mixed, other)
	e.join(t, matching, one)
	if got := e.search(t, d, project.Filter{Users: &query.Relation[project.UserFilter]{Every: emailIs(email)}}); !sameIDs(got, matching, empty) {
		t.Errorf("every: projects %v, want %v", got, []uuid.UUID{matching, empty})
	}
	if got := e.search(t, d, project.Filter{Users: &query.Relation[project.UserFilter]{Exists: ptr(false)}}); !sameIDs(got, empty) {
		t.Errorf("exists false: projects %v, want %v", got, empty)
	}
}

// The users of a relation are the ready ones unless the mode names a state; exists counts the
// ready ones only.
func TestUsersRelationReadsTheReadyUsersByDefault(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	live, gone := e.project(t, d), e.project(t, d)
	alive, aliveEmail := e.user(t, d)
	deleted, deletedEmail := e.user(t, d)
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET state = 'deleted', deleted_at = now() WHERE id = $1`, deleted); err != nil {
		t.Fatal(err)
	}
	e.join(t, live, alive)
	e.join(t, gone, deleted)
	deletedState := lifecycle.StateDeleted
	byState := &project.UserFilter{Email: emailIs(deletedEmail).Email, State: &query.EnumFilter[lifecycle.State]{Equals: &deletedState}}
	for label, c := range map[string]struct {
		rel  query.Relation[project.UserFilter]
		want []uuid.UUID
	}{
		"some leaves the deleted user out":   {query.Relation[project.UserFilter]{Some: emailIs(deletedEmail)}, nil},
		"some with a state reads it":         {query.Relation[project.UserFilter]{Some: byState}, []uuid.UUID{gone}},
		"none does not see the deleted user": {query.Relation[project.UserFilter]{None: emailIs(deletedEmail)}, []uuid.UUID{live, gone}},
		"exists true counts the ready only":  {query.Relation[project.UserFilter]{Exists: ptr(true)}, []uuid.UUID{live}},
		"exists false":                       {query.Relation[project.UserFilter]{Exists: ptr(false)}, []uuid.UUID{gone}},
		"some with a state and exists true":  {query.Relation[project.UserFilter]{Some: byState, Exists: ptr(true)}, nil},
		"some with a state and exists false": {query.Relation[project.UserFilter]{Some: byState, Exists: ptr(false)}, []uuid.UUID{gone}},
		"every on the ready user":            {query.Relation[project.UserFilter]{Every: emailIs(aliveEmail)}, []uuid.UUID{live, gone}},
	} {
		rel := c.rel
		if got := e.search(t, d, project.Filter{Users: &rel}); !sameIDs(got, c.want...) {
			t.Errorf("%s: projects %v, want %v", label, got, c.want)
		}
	}
}

// actor inserts a user that holds the READ of the projects of the domain and the READ of the
// users in readable, and returns the context of its requests.
func (e relationEnv) actor(t *testing.T, d entity.DomainID, readable ...uuid.UUID) context.Context {
	t.Helper()
	id, _ := e.user(t, d)
	grant := func(scopeType string, scopeID uuid.UUID, typ string) {
		var role uuid.UUID
		err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ('r-'||$1::text, 'custom', 'ready', $2, $3) RETURNING id`,
			suffix(), scopeType, scopeID).Scan(&role)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, typ, int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, id, role); err != nil {
			t.Fatal(err)
		}
	}
	grant("domain", d.UUID(), "project")
	for _, u := range readable {
		grant("user", u, "user")
	}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	a := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](id), Role: rbac.User}
	return requestctx.WithActor(ctx, requestctx.UserActor(a, a))
}

// actorOfProject is actor with the READ of each type in the project.
func (e relationEnv) actorOfProject(t *testing.T, d entity.DomainID, projectID uuid.UUID, types ...string) context.Context {
	t.Helper()
	ctx := e.actor(t, d)
	a, ok := requestctx.ActingUser(ctx)
	if !ok {
		t.Fatal("no acting user")
	}
	for _, typ := range types {
		var role uuid.UUID
		err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ('r-'||$1::text, 'custom', 'ready', 'project', $2) RETURNING id`,
			suffix(), projectID).Scan(&role)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`, role, typ, int16(rbac.PermissionRead)); err != nil {
			t.Fatal(err)
		}
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, a.ID.UUID(), role); err != nil {
			t.Fatal(err)
		}
	}
	return ctx
}

// SearchDeployments is a ReadUnder: a user without the READ of the deployments in the project
// gets an empty page and a holder of it gets no error, while the project still reads.
func TestSearchDeploymentsAnswersAnEmptyPageWithoutTheBit(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	p := entity.NewID[entity.ProjectKind](e.project(t, d))
	res, err := e.s.SearchDeployments(adminCtx(), p, deployment.SearchInput{})
	if err != nil || len(res.Items) != 0 {
		t.Fatalf("superadmin SearchDeployments = %+v, %v, want an empty page and no error", res, err)
	}
	none := e.actor(t, d)
	res, err = e.s.SearchDeployments(none, p, deployment.SearchInput{})
	if err != nil || len(res.Items) != 0 || res.Total != 0 {
		t.Fatalf("SearchDeployments without the bit = %+v, %v, want an empty page and no error", res, err)
	}
}

// A scoped search reads the users of a project the acting user may read only: a user the actor
// may not read neither matches a filter nor hides a project from none.
func TestScopedSearchLimitsTheUsersOfTheRelationToTheReadableOnes(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	visible, hidden := e.project(t, d), e.project(t, d)
	seen, seenEmail := e.user(t, d)
	secret, secretEmail := e.user(t, d)
	e.join(t, visible, seen)
	e.join(t, hidden, secret)
	ctx := e.actor(t, d, seen)
	for label, c := range map[string]struct {
		rel  query.Relation[project.UserFilter]
		want []uuid.UUID
	}{
		"some of a readable user":     {query.Relation[project.UserFilter]{Some: emailIs(seenEmail)}, []uuid.UUID{visible}},
		"some of a user not readable": {query.Relation[project.UserFilter]{Some: emailIs(secretEmail)}, nil},
		"none of a user not readable": {query.Relation[project.UserFilter]{None: emailIs(secretEmail)}, []uuid.UUID{visible, hidden}},
		"exists true":                 {query.Relation[project.UserFilter]{Exists: ptr(true)}, []uuid.UUID{visible}},
		"exists false":                {query.Relation[project.UserFilter]{Exists: ptr(false)}, []uuid.UUID{hidden}},
		"every of the readable user":  {query.Relation[project.UserFilter]{Every: emailIs(seenEmail)}, []uuid.UUID{visible, hidden}},
	} {
		rel := c.rel
		res, err := e.s.ScopedSearch(ctx, []project.Scope{project.DomainScope(d)}, project.SearchInput{Filter: project.Filter{Users: &rel}})
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		if got := projectIDs(res.Items); !sameIDs(got, c.want...) {
			t.Errorf("%s: projects %v, want %v", label, got, c.want)
		}
	}
	// The admin search reads every user.
	if got := e.search(t, d, project.Filter{Users: &query.Relation[project.UserFilter]{Some: emailIs(secretEmail)}}); !sameIDs(got, hidden) {
		t.Errorf("admin some of the hidden user: projects %v, want %v", got, hidden)
	}
	// An Or branch on a user the actor may not read matches no project.
	or := project.Filter{Or: []project.Filter{{Users: &query.Relation[project.UserFilter]{Some: emailIs(secretEmail)}}}}
	res, err := e.s.ScopedSearch(ctx, []project.Scope{project.DomainScope(d)}, project.SearchInput{Filter: or})
	if err != nil {
		t.Fatal(err)
	}
	if got := projectIDs(res.Items); slices.Contains(got, hidden) {
		t.Errorf("or of the hidden user matched the project %v", hidden)
	}
	// A superadmin reads every user, so nothing is limited.
	res, err = e.s.ScopedSearch(adminCtx(), []project.Scope{project.DomainScope(d)}, project.SearchInput{Filter: project.Filter{Users: &query.Relation[project.UserFilter]{Some: emailIs(secretEmail)}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := projectIDs(res.Items); !slices.Contains(got, hidden) {
		t.Errorf("superadmin some of the hidden user did not match the project %v", hidden)
	}
}

func TestProjectDeploymentFilterKeepsTheNullDesiredReplicaCounts(t *testing.T) {
	two := int64(2)
	for name, c := range map[string]struct {
		filter query.IntFilter
		null   bool
	}{
		"equals":     {query.IntFilter{Equals: &two}, false},
		"not equals": {query.IntFilter{NotEquals: &two}, true},
	} {
		st, err := deploymentSpec(t).Statement(search.Query{
			Where: projectstore.DeploymentCond(deployment.Filter{DesiredReplicaCount: &c.filter}), Columns: []schema.AnyCol{schema.DeploymentsID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(st.SQL, `"desired_replica_count" IS NULL OR NOT`); got != c.null {
			t.Errorf("%s: matches NULL = %v, want %v: %s", name, got, c.null, st.SQL)
		}
	}
}

func TestProjectDomainDescriptionFilterKeepsTheNullRows(t *testing.T) {
	text := "about"
	for name, c := range map[string]struct {
		filter query.StringFilter
		null   bool
	}{
		"equals":     {query.StringFilter{Equals: &text}, false},
		"not equals": {query.StringFilter{NotEquals: &text}, true},
	} {
		st, err := projectSpec(t).Statement(search.Query{
			Where:   projectstore.FilterCond(project.Filter{Domain: &query.Relation[project.DomainFilter]{Some: &project.DomainFilter{Description: &c.filter}}}),
			Columns: []schema.AnyCol{schema.ProjectsID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(st.SQL, `"description" IS NULL OR NOT`); got != c.null {
			t.Errorf("%s: matches NULL = %v, want %v: %s", name, got, c.null, st.SQL)
		}
	}
}
