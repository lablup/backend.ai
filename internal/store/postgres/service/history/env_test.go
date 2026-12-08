package historystore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/postgres"
	rbacstore "github.com/lablup/backend.ai/internal/store/postgres/rbac"
	historystore "github.com/lablup/backend.ai/internal/store/postgres/service/history"
	"github.com/lablup/backend.ai/internal/store/postgres/writepos"
)

// typeDomain is the entity type of the targets the tests use.
const typeDomain entity.Type = "domain"

type env struct {
	pool  *pgxpool.Pool
	store *historystore.Store
	deps  historystore.Deps
	// admin is a superadmin, monitor a monitor and user a user with no role.
	admin, monitor, user context.Context
}

func principalCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	return rbac.WithPrincipal(ctx, rbac.Principal{
		UserID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		Role:   role,
	})
}

func userOf(ctx context.Context) uuid.UUID {
	p, _ := rbac.PrincipalFrom(ctx)
	return p.UserID.UUID()
}

func newEnv(t *testing.T) *env { return newEnvWith(t, nil, historystore.Options{}) }

// newEnvWith is newEnv with a standby: a pool on another database that the replay record
// says replayed the position 100.
func newEnvWith(t *testing.T, standby *pgxpool.Pool, opts historystore.Options) *env {
	t.Helper()
	pool := dbtest.New(t)
	ctx := t.Context()
	// The users table is outside the graph; the rows of user_roles name a user id only.
	if _, err := pool.Exec(ctx, `ALTER TABLE user_roles DROP CONSTRAINT fk_user_roles_user_id_users`); err != nil {
		t.Fatal(err)
	}
	pools := postgres.NewPools(pool, nil, nil, "")
	if standby != nil {
		replay := postgres.NewReplay(time.Hour, nil)
		replay.Observe(100, 0)
		pools = postgres.NewPools(pool, standby, replay, "standby")
	}
	globalID, err := rbacstore.LoadGlobalID(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	deps := historystore.Deps{
		Pools:     pools,
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), globalID),
		Positions: writepos.New(),
		Options:   opts,
	}
	store, err := historystore.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	return &env{
		pool: pool, store: store, deps: deps,
		admin: principalCtx(rbac.Superadmin), monitor: principalCtx(rbac.Monitor), user: principalCtx(rbac.User),
	}
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *env) one(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// grant gives the user a role of the scope that holds READ on the subject type.
func (e *env) grant(t *testing.T, user uuid.UUID, scope entity.RuntimeID, subject entity.Type) {
	t.Helper()
	role := e.one(t, `INSERT INTO roles (name, status, scope_type, scope_id) VALUES ($1, 'active', $2, $3) RETURNING id`,
		"role-"+uuid.Must(uuid.NewV7()).String(), string(scope.Type), scope.UUID)
	e.exec(t, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(subject), int16(rbac.PermissionRead))
	e.exec(t, `INSERT INTO user_roles (user_id, role_id) VALUES ($1, $2)`, user, role)
}

// grantGlobal lets the user read the history records as a whole.
func (e *env) grantGlobal(t *testing.T, user uuid.UUID, subject entity.Type) {
	t.Helper()
	globalID, err := rbacstore.LoadGlobalID(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	e.grant(t, user, globalID, subject)
}

// target adds a domain with its permission graph node, which owns and governs itself, and
// lets the user read it. It returns the domain id and the node.
func (e *env) target(t *testing.T, user uuid.UUID) (history.Target, uuid.UUID) {
	t.Helper()
	id := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
	node := e.one(t, `INSERT INTO virtual_entities (entity_type, entity_id) VALUES ($1, $2) RETURNING id`, string(id.Type), id.UUID)
	e.exec(t, `INSERT INTO entity_memberships (virtual_entity_id, member_entity_id, capped) VALUES ($1, $1, false)`, node)
	e.exec(t, `INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id, permission_cap) VALUES ($1, $1, NULL)`, node)
	e.grant(t, user, id, typeDomain)
	return history.Target{Type: id.Type, ID: id.UUID}, node
}

// purge removes the node of the target, as the purge of the entity does. The history rows stay.
func (e *env) purge(t *testing.T, node uuid.UUID) {
	t.Helper()
	e.exec(t, `DELETE FROM entity_memberships WHERE virtual_entity_id = $1 OR member_entity_id = $1`, node)
	e.exec(t, `DELETE FROM scope_bindings WHERE virtual_entity_id = $1 OR scope_entity_id = $1`, node)
	e.exec(t, `DELETE FROM virtual_entities WHERE id = $1`, node)
}

// row is a row of transition_history to seed. Zero fields take the values of a successful
// lifecycle change.
type row struct {
	target   history.Target
	category string
	from     *string
	to       string
	result   string
	actor    *uuid.UUID
	worker   bool // actor_type is worker, with no actor id
	at       time.Time
	id       uuid.UUID
}

// ago is a time that long before now, so a row is settled when the window is shorter.
func ago(d time.Duration) time.Time { return time.Now().Add(-d).Truncate(time.Microsecond) }

func str(s string) *string { return &s }

// insert seeds the row and returns its id.
func (e *env) insert(t *testing.T, r row) uuid.UUID {
	t.Helper()
	if r.category == "" {
		r.category = "lifecycle"
	}
	if r.to == "" {
		r.to = "deleted"
	}
	if r.result == "" {
		r.result = "success"
	}
	if r.id == uuid.Nil {
		r.id = uuid.Must(uuid.NewV7())
	}
	if r.at.IsZero() {
		r.at = ago(time.Hour)
	}
	e.exec(t, `INSERT INTO transition_history (id, created_at, updated_at, target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
		VALUES ($1, $2, $2, $3, $4, $5, $6, $7, CASE WHEN $10 THEN 'worker' WHEN $8::uuid IS NULL THEN NULL ELSE 'user' END, $8, $9)`,
		r.id, r.at, string(r.target.Type), r.target.ID, r.category, r.from, r.to, r.actor, r.result, r.worker)
	return r.id
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Code() != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

// ids lists the record ids of a page.
func ids(p history.CursorPage) []uuid.UUID {
	out := make([]uuid.UUID, len(p.Items))
	for i, it := range p.Items {
		out[i] = it.Record.ID.UUID()
	}
	return out
}
