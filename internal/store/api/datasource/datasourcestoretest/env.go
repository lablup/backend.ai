// Package datasourcestoretest builds the data source store on a test database for the tests of
// the store and of the API layers. The gate and the audit log are the real ones.
package datasourcestoretest

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	datasourcestore "github.com/lablup/backend.ai/internal/store/api/datasource"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/secretcol"
)

// Env is a data source store on a test database with the contexts of three callers.
type Env struct {
	Pool  *pgxpool.Pool
	Store *datasourcestore.Store
	// Admin is a context of a superadmin, Monitor of a monitor and User of a user with no
	// permission.
	Admin   context.Context
	Monitor context.Context
	User    context.Context
}

// New builds the store on pool, which dbtest.New returns.
func New(t *testing.T, pool *pgxpool.Pool, kinds datasource.Kinds) *Env {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := datasourcestore.New(datasourcestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
		Graph:    graph.New(),
		Secrets:  Secrets(t),
		Kinds:    kinds,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Env{
		Pool: pool, Store: store,
		Admin: userContext(rbac.Superadmin), Monitor: userContext(rbac.Monitor), User: userContext(rbac.User),
	}
}

// Secrets returns a secret pool with a key of its own.
func Secrets(t *testing.T) *secret.Pool {
	t.Helper()
	p, err := secretcol.Config{
		WriteProviderType: secret.ProviderConfig,
		ConfigProvider: &secret.ConfigProviderOptions{ActiveKeyID: "v1", Keys: map[string]string{
			"v1": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, secret.KeySize)),
		}},
	}.Pool()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func userContext(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// Agent inserts an agent and returns its id.
func (e *Env) Agent(t *testing.T) entity.AgentID {
	t.Helper()
	suffix := uuid.NewSHA1(uuid.Nil, []byte(t.Name())).String()[:8] + uuid.Must(uuid.NewV7()).String()[24:]
	var id uuid.UUID
	err := e.Pool.QueryRow(t.Context(), `WITH p AS (
		INSERT INTO scheduling_profiles (name, scheduler, handler_options) VALUES ($1, 'fifo', '{}') RETURNING id
	), g AS (
		INSERT INTO resource_groups (name, scheduling_profile_id) SELECT $1, id FROM p RETURNING id
	)
	INSERT INTO agents (name, resource_group_id, version, architecture) SELECT $1, id, '1', 'x86_64' FROM g RETURNING id`, "a"+suffix).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.AgentKind](id)
}

// Count returns the count the query selects.
func (e *Env) Count(t *testing.T, query string) int {
	t.Helper()
	var n int
	if err := e.Pool.QueryRow(t.Context(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
