package sessiongroupstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	sessiongroupstore "github.com/lablup/backend.ai/internal/store/api/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool    *pgxpool.Pool
	store   *sessiongroupstore.Store
	admin   context.Context
	user    entity.UserID
	project entity.ProjectID
	domain  entity.DomainID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := sessiongroupstore.New(sessiongroupstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, store: s}
	f := insertFixture(t, pool)
	e.domain, e.user, e.project = f.domain, f.user, f.project
	u := requestctx.ActorUser{ID: e.user, Role: rbac.Superadmin}
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	e.admin = requestctx.WithActor(ctx, requestctx.UserActor(u, u))
	return e
}

// fixture is the rows a test needs: a domain with a user and a project.
type fixture struct {
	domain  entity.DomainID
	user    entity.UserID
	project entity.ProjectID
}

func insertFixture(t *testing.T, pool *pgxpool.Pool) fixture {
	t.Helper()
	ctx := t.Context()
	name := "sg-" + uuid.Must(uuid.NewV7()).String()[:8]
	var domainID, userID, projectID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, name).Scan(&domainID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ($1, 0, 0, 0)`, "pp-"+name); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO projects (domain_id, name, type, state, total_resource_slots, allowed_vfolder_hosts, resource_policy)
		VALUES ($1, $2, 'general', 'ready', '{}', '{}', $3) RETURNING id`, domainID, name, "pp-"+name).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	f := fixture{entity.NewID[entity.DomainKind](domainID), entity.NewID[entity.UserKind](userID), entity.NewID[entity.ProjectKind](projectID)}
	provision(t, pool, f.domain.Runtime(), f.project.Runtime(), f.user.Runtime())
	return f
}

// provision gives each entity its graph node, which the scopes of a create need.
func provision(t *testing.T, pool *pgxpool.Pool, ids ...entity.RuntimeID) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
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

// ownerCtx is the user of the fixture as a user with no system role.
func (e *env) ownerCtx() context.Context {
	u := requestctx.ActorUser{ID: e.user, Role: rbac.User}
	ctx := requestctx.WithRequestID(context.Background(), "request-2")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// grantOwner gives the user a role of its own scope that holds the bits on the session groups.
func (e *env) grantOwner(t *testing.T, bits ...rbac.Permission) {
	t.Helper()
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('owner-'||gen_random_uuid()::text, 'custom', 'ready', 'user', $1) RETURNING id`, e.user.UUID()).Scan(&role); err != nil {
		t.Fatal(err)
	}
	for _, b := range bits {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'session_group', $2, true)`, role, int16(b)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, e.user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

// ownByReplicaGroup makes a replica group own the session group. A deployment row needs the rows
// of its revision, image and vfolder, so the foreign key to the deployment is dropped instead.
func (e *env) ownByReplicaGroup(t *testing.T, g sessiongroup.SessionGroup) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE replica_groups DROP CONSTRAINT IF EXISTS fk_replica_groups_deployment_id_deployments`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO replica_groups (deployment_id, session_group_id, state, state_changed_at)
		VALUES (gen_random_uuid(), $1, 'ready', now())`, g.ID.UUID()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) create(t *testing.T) sessiongroup.SessionGroup {
	t.Helper()
	g, err := e.store.Create(e.admin, sessiongroup.CreateInput{ProjectID: e.project, Direction: sessiongroup.DirectionSpread, Enforcement: sessiongroup.EnforcementPreferred})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestCreateOwnsTheGroupAndReadsItsDomain(t *testing.T) {
	e := newEnv(t)
	g := e.create(t)
	got, err := e.store.Get(e.admin, g.ID)
	if err != nil || got.OwnerUserID != e.user || got.DomainID != e.domain || got.ProjectID != e.project {
		t.Fatalf("get = %+v, %v; want the group of the acting user in the project and its domain", got, err)
	}
}

func TestScopedSearchReadsADomainAsItsProjects(t *testing.T) {
	e := newEnv(t)
	g := e.create(t)
	for _, sc := range []sessiongroup.Scope{sessiongroup.DomainScope(e.domain), sessiongroup.ProjectScope(e.project), sessiongroup.UserScope(e.user)} {
		res, err := e.store.ScopedSearch(e.admin, []sessiongroup.Scope{sc}, sessiongroup.SearchInput{})
		if err != nil || len(res.Items) != 1 || res.Items[0].ID != g.ID {
			t.Errorf("scope %v: %+v, %v; want the group", sc.Kind, res.Items, err)
		}
	}
}

func TestUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	g := e.create(t)
	d := sessiongroup.DirectionPack
	got, err := e.store.Update(e.admin, g.ID, sessiongroup.UpdateInput{Direction: &d})
	if err != nil || got.Direction != sessiongroup.DirectionPack || got.Enforcement != sessiongroup.EnforcementPreferred {
		t.Fatalf("update = %+v, %v", got, err)
	}
	if _, err := e.store.Purge(e.admin, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, g.ID); !errors.Is(err, errcode.NotFound) {
		t.Errorf("get after purge = %v, want not found", err)
	}
}

func TestOwnerReadsAndUpdatesTheGroup(t *testing.T) {
	e := newEnv(t)
	g := e.create(t)
	e.grantOwner(t, rbac.PermissionRead, rbac.PermissionUpdate)
	owner := e.ownerCtx()
	got, err := e.store.Get(owner, g.ID)
	if err != nil || got.ID != g.ID {
		t.Fatalf("get by the owner = %+v, %v; want the group", got, err)
	}
	d := sessiongroup.DirectionPack
	upd, err := e.store.Update(owner, g.ID, sessiongroup.UpdateInput{Direction: &d})
	if err != nil || upd.Direction != sessiongroup.DirectionPack {
		t.Fatalf("update by the owner = %+v, %v; want the group packed", upd, err)
	}
}

func TestAReplicaGroupOwnedGroupIsHidden(t *testing.T) {
	e := newEnv(t)
	g := e.create(t)
	e.ownByReplicaGroup(t, g)
	if _, err := e.store.Get(e.admin, g.ID); !errors.Is(err, errcode.NotFound) {
		t.Errorf("get = %v, want not found", err)
	}
	res, err := e.store.ScopedSearch(e.admin, []sessiongroup.Scope{sessiongroup.ProjectScope(e.project)}, sessiongroup.SearchInput{})
	if err != nil || len(res.Items) != 0 {
		t.Errorf("scoped search = %+v, %v; want no group", res.Items, err)
	}
	if _, err := e.store.Purge(e.admin, g.ID); !errors.Is(err, errcode.Conflict) {
		t.Errorf("purge = %v, want conflict", err)
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	e.create(t)
	spec, orders := sessiongroupstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// A session group is found by its sessions: the groups with a matching session, and exists false
// for the groups with none.
func TestSearchGroupsByTheirSessions(t *testing.T) {
	e := newEnv(t)
	with, without := e.create(t), e.create(t)
	session := uuid.Must(uuid.NewV7())
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, session_group_id)
			VALUES ($1, 'in-group', 'interactive', 0, 0, 1, $2, $3, 'running', 'strict', '{}', 'running', now(), now(), $4)`,
			session, uuid.Must(uuid.NewV7()), e.project.UUID(), with.ID.UUID())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(f sessiongroup.Filter) []entity.SessionGroupID {
		t.Helper()
		f.ProjectID = &query.UUIDFilter{Equals: new(e.project.UUID())}
		res, err := e.store.GlobalSearch(e.admin, sessiongroup.SearchInput{Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]entity.SessionGroupID, len(res.Items))
		for i, it := range res.Items {
			out[i] = it.ID
		}
		return out
	}
	name, running, none := "in-group", "running", false
	if got := ids(sessiongroup.Filter{Sessions: &query.Relation[sessiongroup.SessionFilter]{
		Some: &sessiongroup.SessionFilter{Name: &query.StringFilter{Equals: &name}, State: &query.EnumFilter[string]{Equals: &running}},
	}}); len(got) != 1 || got[0] != with.ID {
		t.Errorf("sessions some = %v, want the group with the session", got)
	}
	if got := ids(sessiongroup.Filter{Sessions: &query.Relation[sessiongroup.SessionFilter]{Exists: &none}}); len(got) != 1 || got[0] != without.ID {
		t.Errorf("sessions exists false = %v, want the group with no session", got)
	}
	other := "other"
	if got := ids(sessiongroup.Filter{Sessions: &query.Relation[sessiongroup.SessionFilter]{
		Every: &sessiongroup.SessionFilter{Name: &query.StringFilter{Equals: &other}},
	}}); len(got) != 1 || got[0] != without.ID {
		t.Errorf("sessions every = %v, want only the group with no session (the empty set satisfies every)", got)
	}
}

// A scoped search reads the sessions of a group only among those the caller may read: a session
// the user may not read never matches, and a group with only such sessions counts as a group with
// no session, so `exists: false` and `every` match it. The group that has a readable session
// is another group.
func TestScopedSearchReadsOnlyReadableSessions(t *testing.T) {
	e := newEnv(t)
	g := e.create(t)
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, session_group_id)
			VALUES (gen_random_uuid(), 'in-group', 'interactive', 0, 0, 1, gen_random_uuid(), $1, 'running', 'strict', '{}', 'running', now(), now(), $2)`,
			e.project.UUID(), g.ID.UUID())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	e.grantOwner(t, rbac.PermissionRead)
	readableGroup := e.create(t)
	e.readableSession(t, readableGroup, "readable")
	name, none := "in-group", false
	other, readable := "other", "readable"
	cases := []struct {
		name        string
		r           query.Relation[sessiongroup.SessionFilter]
		admin, user int
	}{
		{"some of the unreadable one", query.Relation[sessiongroup.SessionFilter]{Some: &sessiongroup.SessionFilter{Name: &query.StringFilter{Equals: &name}}}, 1, 0},
		{"some of the readable one", query.Relation[sessiongroup.SessionFilter]{Some: &sessiongroup.SessionFilter{Name: &query.StringFilter{Equals: &readable}}}, 1, 1},
		{"exists false", query.Relation[sessiongroup.SessionFilter]{Exists: &none}, 0, 1},
		{"every of another name", query.Relation[sessiongroup.SessionFilter]{Every: &sessiongroup.SessionFilter{Name: &query.StringFilter{Equals: &other}}}, 0, 1},
	}
	for _, c := range cases {
		f := sessiongroup.Filter{Sessions: &c.r}
		scopes := []sessiongroup.Scope{sessiongroup.UserScope(e.user)}
		res, err := e.store.ScopedSearch(e.admin, scopes, sessiongroup.SearchInput{Filter: f})
		if err != nil || len(res.Items) != c.admin {
			t.Errorf("%s as a superadmin = %d groups, %v, want %d", c.name, len(res.Items), err, c.admin)
		}
		res, err = e.store.ScopedSearch(e.ownerCtx(), scopes, sessiongroup.SearchInput{Filter: f})
		if err != nil || len(res.Items) != c.user {
			t.Errorf("%s as the owner = %d groups, %v, want %d", c.name, len(res.Items), err, c.user)
		}
	}
}

// readableSession adds a session to the group that the user may read: the user has the read
// permission on the session itself.
func (e *env) readableSession(t *testing.T, g sessiongroup.SessionGroup, name string) {
	t.Helper()
	var id uuid.UUID
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, session_group_id)
			VALUES (gen_random_uuid(), $3, 'interactive', 0, 0, 1, gen_random_uuid(), $1, 'running', 'strict', '{}', 'running', now(), now(), $2) RETURNING id`,
			e.project.UUID(), g.ID.UUID(), name).Scan(&id); err != nil {
			return err
		}
		return graph.New().ProvisionIn(t.Context(), tx, entity.NewID[entity.SessionKind](id).Runtime(), []entity.RuntimeID{e.project.Runtime()})
	})
	if err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('session-'||gen_random_uuid()::text, 'custom', 'ready', 'session', $1) RETURNING id`, id).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'session', $2, true)`, role, int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, e.user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}
