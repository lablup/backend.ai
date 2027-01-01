package idlecheckerstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	idlecheckerstore "github.com/lablup/backend.ai/internal/store/api/idlechecker"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// lister is the Lister of the store: every caller sees the enabled types only.
type lister struct{ all bool }

func (l lister) ListsAll(context.Context) (bool, error) { return l.all, nil }

type env struct {
	pool   *pgxpool.Pool
	store  *idlecheckerstore.Store
	admin  context.Context
	user   context.Context
	global entity.RuntimeID
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx, _ := userCtxWithID(role)
	return ctx
}

func userCtxWithID(role rbac.SystemRole) (context.Context, entity.UserID) {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), user
}

// buildStore builds the store on pool.
func buildStore(t *testing.T, pool *pgxpool.Pool, gate *rbacstore.Gate) *idlecheckerstore.Store {
	t.Helper()
	registry, err := idlechecker.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	store, err := idlecheckerstore.New(idlecheckerstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		Registry: registry,
		Lister:   lister{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// newEnv builds the store on a test database; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	store := buildStore(t, pool, gate)
	return &env{pool: pool, store: store, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), global: gate.GlobalID()}
}

// scope makes a node of the scope type in the permission graph, as the entity of that type does
// when it is created.
func (e *env) scope(t *testing.T, st idlechecker.ScopeType) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(t.Context(), tx, entity.RuntimeID{Type: st.EntityType(), UUID: id}, []entity.RuntimeID{e.global}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return id
}

// memberOf returns the context of a user with a role of the scope that holds READ on the idle
// checkers. The users table is outside the graph, so the foreign key of the relation is dropped.
func (e *env) memberOf(t *testing.T, st idlechecker.ScopeType, scope uuid.UUID) context.Context {
	t.Helper()
	ctx := t.Context()
	if _, err := e.pool.Exec(ctx, `ALTER TABLE role_user_relations DROP CONSTRAINT IF EXISTS fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('member-' || $2::uuid::text, 'custom', 'ready', $1, $2::uuid) RETURNING id`, string(st.EntityType()), scope).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(idlechecker.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	uctx, user := userCtxWithID(rbac.User)
	if _, err := e.pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
	return uctx
}

// session inserts a pending session. The foreign keys of the row are not enforced.
func (e *env) session(t *testing.T) entity.SessionID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`SET LOCAL session_replication_role = replica`,
	} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
		VALUES ($1, gen_random_uuid()::text, 'interactive', 0, 1, $2, $2, 'pending', 'strict', '{}', 'running', now(), now())`, id, uuid.Must(uuid.NewV7())); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.SessionKind](id)
}
