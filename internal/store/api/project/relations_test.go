package projectstore_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/audit"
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
			[]string{"virtual_entities", "entity_memberships", "users"},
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
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return relationEnv{pool: pool, s: s}
}

// project inserts a ready project of the domain and returns its id.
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
	return id
}

// user inserts a ready user of the domain and returns its id and its email.
func (e relationEnv) user(t *testing.T, d entity.DomainID) (uuid.UUID, string) {
	t.Helper()
	name := "u" + suffix()
	for _, q := range []string{
		`INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ($1::text, 0, 0, 0, 0)`,
	} {
		if _, err := e.pool.Exec(t.Context(), q, name); err != nil {
			t.Fatal(err)
		}
	}
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready'
		FROM (SELECT id FROM resource_policies LIMIT 1) rp, (SELECT id FROM storage_policies LIMIT 1) sp RETURNING id`, name, d.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, name + "@example.com"
}

// join makes the user a member of the project through their nodes.
func (e relationEnv) join(t *testing.T, projectID, userID uuid.UUID) {
	t.Helper()
	node := func(typ string, id uuid.UUID) uuid.UUID {
		var n uuid.UUID
		err := e.pool.QueryRow(t.Context(), `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, typ, id).Scan(&n)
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

// adminProjects(filter: {users: {some: {email: ...}}}) returns the projects of that user only.
func TestSearchByTheUsersOfAProject(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	with, without := e.project(t, d), e.project(t, d)
	member, email := e.user(t, d)
	e.join(t, with, member)
	for name, c := range map[string]struct {
		rel  query.Relation[project.UserFilter]
		want []uuid.UUID
	}{
		"some":        {query.Relation[project.UserFilter]{Some: &project.UserFilter{Email: &query.StringFilter{Equals: &email}}}, []uuid.UUID{with}},
		"none":        {query.Relation[project.UserFilter]{None: &project.UserFilter{Email: &query.StringFilter{Equals: &email}}}, []uuid.UUID{without}},
		"exists true": {query.Relation[project.UserFilter]{Exists: ptr(true)}, []uuid.UUID{with}},
	} {
		rel := c.rel
		res, err := e.s.GlobalSearch(adminCtx(), project.SearchInput{Filter: project.Filter{DomainID: &query.UUIDFilter{Equals: ptr(d.UUID())}, Users: &rel}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(res.Items) != len(c.want) || res.Items[0].ID.UUID() != c.want[0] {
			t.Errorf("%s: got %d projects, want %v", name, len(res.Items), c.want)
		}
	}
}
