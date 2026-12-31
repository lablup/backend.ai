package resourceslottypestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	resourceslottypestore "github.com/lablup/backend.ai/internal/store/api/resourceslottype"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool  *pgxpool.Pool
	store *resourceslottypestore.Store
	admin context.Context
	user  context.Context
	// reader holds a role with READ on the resource slot types in the public scope.
	reader context.Context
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

// grantPublicRead gives the user a role of the public scope with READ on the resource slot
// types. The users table is outside the graph, so the foreign key of the relation is dropped.
func grantPublicRead(t *testing.T, pool *pgxpool.Pool, public entity.RuntimeID, user entity.UserID) {
	t.Helper()
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `ALTER TABLE role_user_relations DROP CONSTRAINT IF EXISTS fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('public-reader', 'custom', 'ready', $1, $2) RETURNING id`, string(public.Type), public.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.ResourceSlotTypeKind{}.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

// buildStore builds the store on pool.
func buildStore(t *testing.T, pool *pgxpool.Pool, gate *rbacstore.Gate) *resourceslottypestore.Store {
	t.Helper()
	store, err := resourceslottypestore.New(resourceslottypestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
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
	seed.NewCudaMemSlot(t, pool)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	store := buildStore(t, pool, gate)
	reader, readerID := userCtxWithID(rbac.User)
	grantPublicRead(t, pool, gate.PublicID(), readerID)
	return &env{pool: pool, store: store, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), reader: reader}
}
