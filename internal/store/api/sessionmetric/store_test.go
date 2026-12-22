package sessionmetricstore_test

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessionmetricstore "github.com/lablup/backend.ai/internal/store/api/sessionmetric"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

type env struct {
	t    *testing.T
	pool interface {
		Begin(context.Context) (pgx.Tx, error)
		QueryRow(context.Context, string, ...any) pgx.Row
	}
	store                          *sessionmetricstore.Store
	domain, project, group         uuid.UUID
	owner, member, outsider, admin uuid.UUID
	source                         uuid.UUID
}

func (e *env) scan(sql string, args ...any) uuid.UUID {
	e.t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(e.t.Context(), sql, args...).Scan(&id); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// tx runs the statements of one transaction with the foreign keys off.
func (e *env) tx(fn func(pgx.Tx) error) {
	e.t.Helper()
	if err := pgx.BeginFunc(e.t.Context(), e.pool, fn); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) newUser(name string) uuid.UUID {
	e.t.Helper()
	e.tx(func(tx pgx.Tx) error {
		_, err := tx.Exec(e.t.Context(), `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ($1, 0, 0, 0, 0)`, name)
		return err
	})
	id := e.scan(`WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state, deleted_at)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready', NULL, NULL FROM rp, sp RETURNING id`, name, e.domain)
	e.provision(entity.NewID[entity.UserKind](id).Runtime())
	return id
}

func (e *env) provision(id entity.RuntimeID, scopes ...entity.RuntimeID) {
	e.t.Helper()
	e.tx(func(tx pgx.Tx) error {
		if len(scopes) == 0 {
			return graph.New().ProvisionGlobal(e.t.Context(), tx, id)
		}
		return graph.New().ProvisionIn(e.t.Context(), tx, id, scopes)
	})
}

// session inserts a session of the user in the project with one kernel on each agent.
func (e *env) session(user uuid.UUID, agents ...uuid.UUID) entity.SessionID {
	e.t.Helper()
	id, group := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.tx(func(tx pgx.Tx) error {
		ctx := e.t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, user_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at, terminated_at)
			VALUES ($1, $5, 'interactive', 0, 1, $2, $3, $4, 'terminated', 'strict', '{}', 'terminated', now(), now(), now())`, id, e.group, e.project, user, id.String()); err != nil {
			return err
		}
		for i, agent := range agents {
			if _, err := tx.Exec(ctx, `INSERT INTO kernels (session_id, kernel_group_id, agent_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at, terminated_at)
				VALUES ($1, $2, $3, $4, 0, 'main', 'terminated', now(), now(), now())`, id, group, agent, i); err != nil {
				return err
			}
		}
		return nil
	})
	sid := entity.NewID[entity.SessionKind](id)
	e.provision(sid.Runtime(), entity.NewID[entity.ProjectKind](e.project).Runtime(), entity.NewID[entity.UserKind](user).Runtime())
	return sid
}

func (e *env) agent(name string, source *uuid.UUID) uuid.UUID {
	e.t.Helper()
	id := e.scan(`INSERT INTO agents (name, resource_group_id, version, architecture) VALUES ($1, $2, '1', 'x86_64') RETURNING id`, name, e.group)
	if source != nil {
		e.scan(`INSERT INTO agent_data_sources (agent_id, signal, data_source_id) VALUES ($1, 'metric', $2) RETURNING agent_id`, id, *source)
	}
	return id
}

// as returns the context of the user with the role, holding the READ of sessions in the scope
// for each of the scopes.
func (e *env) as(user uuid.UUID, role rbac.SystemRole, scopes ...entity.RuntimeID) context.Context {
	e.t.Helper()
	for _, s := range scopes {
		id := e.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (gen_random_uuid()::text, 'custom', 'ready', $1, $2) RETURNING id`, string(s.Type), s.UUID)
		e.scan(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'session', $2, true) RETURNING role_id`, id, int16(rbac.PermissionRead))
		e.scan(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2) RETURNING role_id`, user, id)
	}
	ctx := requestctx.WithRequestID(context.Background(), "request")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](user), Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := secretcol.Config{}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessionmetricstore.New(sessionmetricstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons)},
		Secrets:  secrets,
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, pool: pool, store: store}
	e.domain = e.scan(`INSERT INTO domains (name, state) VALUES ('home', 'ready') RETURNING id`)
	e.provision(entity.NewID[entity.DomainKind](e.domain).Runtime())
	e.tx(func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
		return err
	})
	e.project = e.scan(`INSERT INTO projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id) VALUES ('p', '{}', '{}', 'pp', 'general', $1) RETURNING id`, e.domain)
	e.provision(entity.NewID[entity.ProjectKind](e.project).Runtime())
	profile := e.scan(`INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ('sp', 'fifo', '{}') RETURNING id`)
	e.group = e.scan(`INSERT INTO resource_groups (name, scheduling_profile_id) VALUES ('rg', $1) RETURNING id`, profile)
	e.source = e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('default', 'metric', 'prometheus', true) RETURNING id`)
	e.owner, e.member, e.outsider, e.admin = e.newUser("owner"), e.newUser("member"), e.newUser("outsider"), e.newUser("admin")
	return e
}

func (e *env) projectScope() sessionmetric.Scope {
	return sessionmetric.Scope{Kind: sessionmetric.ScopeProject, ID: e.project}
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	if got, ok := errcode.KindOf(err); !ok || got != kind {
		t.Fatalf("err = %v, want %s", err, kind)
	}
}

func TestAuthorizeScopes(t *testing.T) {
	e := newEnv(t)
	mine := e.session(e.member)
	e.session(e.owner)
	project := entity.NewID[entity.ProjectKind](e.project).Runtime()
	user := entity.NewID[entity.UserKind](e.member).Runtime()

	whole, err := e.store.Authorize(e.as(e.owner, rbac.User, project), sessionmetric.Request{Scope: e.projectScope()})
	if err != nil || whole.Partial || whole.DataSource.UUID() != e.source {
		t.Fatalf("whole = %+v, %v", whole, err)
	}

	// The roles of the own user scope reach the own sessions of the project only.
	member := e.as(e.member, rbac.User, user)
	for _, scope := range []sessionmetric.Scope{e.projectScope(), {Kind: sessionmetric.ScopeDomain, ID: e.domain}} {
		part, err := e.store.Authorize(member, sessionmetric.Request{Scope: scope})
		if err != nil || !part.Partial || !slices.Equal(part.Sessions, []entity.SessionID{mine}) {
			t.Fatalf("%s: part = %+v, %v", scope.Kind, part, err)
		}
	}

	_, err = e.store.Authorize(e.as(e.outsider, rbac.User), sessionmetric.Request{Scope: e.projectScope()})
	wantKind(t, err, errcode.Forbidden)
	_, err = e.store.Authorize(e.as(e.outsider, rbac.User), sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeSession, ID: mine.UUID()}})
	wantKind(t, err, errcode.Forbidden)

	for _, scope := range []sessionmetric.Scope{
		{Kind: sessionmetric.ScopeAgent, ID: uuid.Must(uuid.NewV7())},
		{Kind: sessionmetric.ScopeResourceGroup, ID: e.group},
		{Kind: sessionmetric.ScopeGlobal},
	} {
		_, err := e.store.Authorize(e.as(e.owner, rbac.User), sessionmetric.Request{Scope: scope})
		wantKind(t, err, errcode.Forbidden)
		for _, role := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor} {
			if _, err := e.store.Authorize(e.as(e.admin, role), sessionmetric.Request{Scope: scope}); err != nil {
				t.Fatalf("%s as %v: %v", scope.Kind, role, err)
			}
		}
	}
}

func TestAuthorizeDataSource(t *testing.T) {
	e := newEnv(t)
	other := e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('other', 'metric', 'prometheus', false) RETURNING id`)
	linked, unlinked := e.agent("linked", &other), e.agent("unlinked", nil)
	one, two := e.session(e.owner, linked), e.session(e.owner, linked, unlinked)
	admin := e.as(e.admin, rbac.Superadmin)
	ofSession := func(id entity.SessionID, asked *datasourceentity.DataSourceID) (sessionmetric.Grant, error) {
		return e.store.Authorize(admin, sessionmetric.Request{Scope: sessionmetric.Scope{Kind: sessionmetric.ScopeSession, ID: id.UUID()}, DataSource: asked})
	}

	got, err := ofSession(one, nil)
	if err != nil || got.DataSource.UUID() != other {
		t.Fatalf("got = %+v, %v", got, err)
	}
	conn, err := e.store.Source(admin, got.DataSource)
	if err != nil || conn.Name != "other" {
		t.Fatalf("conn = %+v, %v", conn, err)
	}
	_, err = ofSession(two, nil)
	wantKind(t, err, errcode.InvalidInput)
	def := entity.NewID[datasourceentity.Kind](e.source)
	_, err = ofSession(one, &def)
	wantKind(t, err, errcode.InvalidInput)

	missing := entity.NewID[datasourceentity.Kind](uuid.Must(uuid.NewV7()))
	_, err = e.store.Authorize(admin, sessionmetric.Request{Scope: e.projectScope(), DataSource: &missing})
	wantKind(t, err, errcode.NotFound)
	e.scan(`UPDATE data_sources SET is_default = false WHERE id = $1 RETURNING id`, e.source)
	_, err = e.store.Authorize(admin, sessionmetric.Request{Scope: e.projectScope()})
	wantKind(t, err, errcode.Unavailable)
}
