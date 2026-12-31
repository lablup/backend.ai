package devicemodelstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	devicemodelstore "github.com/lablup/backend.ai/internal/store/api/devicemodel"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type env struct {
	pool  *pgxpool.Pool
	store *devicemodelstore.Store
	graph *graph.Writer
	// public is the public scope.
	public entity.RuntimeID
	admin  context.Context
	user   context.Context
	// reader holds a role with READ on the device models in the public scope.
	reader context.Context
}

func userCtxWithID(role rbac.SystemRole) (context.Context, entity.UserID) {
	ctx := anonymousCtx()
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), user
}

// anonymousCtx is the context of a request with no login.
func anonymousCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	return requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
}

// grantPublicRead gives the user a role of the public scope with READ on the device models. The
// users table is outside the graph, so the foreign key of the relation is dropped.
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
		role, string(devicemodelentity.Kind{}.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

// deviceModelRow is the columns of a device model a test sets. A nil column is NULL.
type deviceModelRow struct {
	vendor, generation *string
	name               string
	memory             int64
}

// add writes a device model and its node created in the public scope.
func (e *env) add(t *testing.T, r deviceModelRow) devicemodelentity.DeviceModelID {
	t.Helper()
	var id devicemodelentity.DeviceModelID
	err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `INSERT INTO device_models (vendor, display_name, generation, memory)
			VALUES ($1, $2, $3, $4) RETURNING id`, r.vendor, r.name, r.generation, r.memory).Scan(&id); err != nil {
			return err
		}
		return e.graph.ProvisionIn(t.Context(), tx, id.Runtime(), []entity.RuntimeID{e.public})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func buildStore(t *testing.T, pool *pgxpool.Pool, gate *rbacstore.Gate) *devicemodelstore.Store {
	t.Helper()
	store, err := devicemodelstore.New(devicemodelstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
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
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	admin, _ := userCtxWithID(rbac.Superadmin)
	user, _ := userCtxWithID(rbac.User)
	reader, readerID := userCtxWithID(rbac.User)
	grantPublicRead(t, pool, gate.PublicID(), readerID)
	return &env{pool: pool, store: buildStore(t, pool, gate), graph: graph.New(), public: gate.PublicID(), admin: admin, user: user, reader: reader}
}
