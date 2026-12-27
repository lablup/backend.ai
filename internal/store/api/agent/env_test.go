package agentstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	agentstore "github.com/lablup/backend.ai/internal/store/api/agent"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	workeragent "github.com/lablup/backend.ai/internal/store/worker/agent"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

type env struct {
	pool  *pgxpool.Pool
	store *agentstore.Store
	// reporter stores the reports of the agents.
	reporter *workeragent.Store
	admin    context.Context
	user     context.Context
	group    entity.ResourceGroupID
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// buildStore builds the store on the pool; a nil pool is a store that only declares.
func buildStore(t *testing.T, pool *pgxpool.Pool, singletons rbacstore.Singletons) *agentstore.Store {
	t.Helper()
	return buildStoreWithAudit(t, pool, singletons, dropAudit{})
}

// buildStoreWithAudit is buildStore with the recorder.
func buildStoreWithAudit(t *testing.T, pool *pgxpool.Pool, singletons rbacstore.Singletons, recorder audit.Recorder) *agentstore.Store {
	t.Helper()
	store, err := agentstore.New(agentstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     recorder,
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// newEnv builds the store on a test database with a default resource group and the slot types
// cpu and mem; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStore(t, pool, singletons)
	reporter, err := workeragent.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, store: store, reporter: reporter, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
	for _, name := range []string{"cpu", "mem"} {
		if _, err := pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, name); err != nil {
			t.Fatal(err)
		}
	}
	e.group = e.resourceGroup(t, "default", true)
	return e
}

// resourceGroup inserts a resource group with its permission graph node.
func (e *env) resourceGroup(t *testing.T, name string, isDefault bool) entity.ResourceGroupID {
	t.Helper()
	var profile, id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp-"+name).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, $2, $3) RETURNING id`, name, isDefault, profile).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rg := entity.NewID[entity.ResourceGroupKind](id)
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, rg.Runtime()) })
	if err != nil {
		t.Fatal(err)
	}
	return rg
}
