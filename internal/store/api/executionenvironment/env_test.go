package executionenvironmentstore_test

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
	"github.com/lablup/backend.ai/internal/store/api/audit"
	executionenvironmentstore "github.com/lablup/backend.ai/internal/store/api/executionenvironment"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool  *pgxpool.Pool
	store *executionenvironmentstore.Store
	admin context.Context
	user  context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// newEnv builds the store on a test database; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store := buildStore(t, pool, singletons, dropAudit{})
	return &env{pool: pool, store: store, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func buildStore(t *testing.T, pool *pgxpool.Pool, singletons rbacstore.Singletons, recorder audit.Recorder) *executionenvironmentstore.Store {
	t.Helper()
	store, err := executionenvironmentstore.New(executionenvironmentstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: recorder, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// resourceGroup inserts a resource group with its permission graph node.
func (e *env) resourceGroup(t *testing.T, name string) entity.ResourceGroupID {
	t.Helper()
	var profile, id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id`, "sp-"+name).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO resource_groups (name, is_default, scheduling_profile_id) VALUES ($1, false, $2) RETURNING id`, name, profile).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rg := entity.NewID[entity.ResourceGroupKind](id)
	err := pgx.BeginFunc(t.Context(), e.pool, func(tx pgx.Tx) error { return graph.New().ProvisionGlobal(t.Context(), tx, rg.Runtime()) })
	if err != nil {
		t.Fatal(err)
	}
	return rg
}

// credential inserts a token credential with the secret.
func (e *env) credential(t *testing.T, name, secret string) entity.CredentialID {
	t.Helper()
	return e.credentialOfKind(t, name, "token", secret)
}

// credentialOfKind inserts a credential of the kind.
func (e *env) credentialOfKind(t *testing.T, name, kind string, secret ...string) entity.CredentialID {
	t.Helper()
	value := "x"
	if len(secret) > 0 {
		value = secret[0]
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO credentials (name, type, secret) VALUES ($1, $2, $3) RETURNING id`, name, kind, value).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.CredentialKind](id)
}

// agentIn inserts an agent of the environment.
func (e *env) agentIn(t *testing.T, name string, group entity.ResourceGroupID, env entity.ExecutionEnvironmentID) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO agents (name, resource_group_id, first_contact_at, architecture, version, compute_plugins, execution_environment_id)
		VALUES ($1, $2, now(), 'x86_64', 'k8s', '{}', $3)`, name, group.UUID(), env.UUID()); err != nil {
		t.Fatal(err)
	}
}
