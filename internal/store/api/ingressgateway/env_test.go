package ingressgatewaystore_test

import (
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	ingressgatewaystore "github.com/lablup/backend.ai/internal/store/api/ingressgateway"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// auditEntries keeps the last entry.
type auditEntries struct {
	mu   sync.Mutex
	last audit.Entry
}

func (a *auditEntries) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last = e
	return nil
}

type env struct {
	pool     *pgxpool.Pool
	store    *ingressgatewaystore.Store
	registry *ingressgateway.Registry
	audit    *auditEntries
	admin    context.Context
}

func userCtx(id entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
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
	registry, err := ingressgateway.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	rec := &auditEntries{}
	store, err := ingressgatewaystore.New(ingressgatewaystore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: rec, Positions: writepos.New()},
		Graph:    graph.New(),
		Registry: registry,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	return &env{pool: pool, store: store, registry: registry, audit: rec, admin: userCtx(admin, rbac.Superadmin)}
}

// id is the result of a statement that returns one id.
func (e *env) id(t *testing.T, sql string, args ...any) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *env) count(t *testing.T, sql string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// cluster makes a kubernetes execution environment with the namespace of its kernels. The
// stores of the environment and its credential are other packages, so it writes the rows.
func (e *env) cluster(t *testing.T, name, namespace string) entity.ExecutionEnvironmentID {
	t.Helper()
	credential := e.id(t, `INSERT INTO credentials (name, type, secret) VALUES ($1, 'token', 'x') RETURNING id`, name)
	return entity.NewID[entity.ExecutionEnvironmentKind](e.id(t, `INSERT INTO execution_environments (name, kind, api_address, credential_id, namespace)
		VALUES ($1, 'kubernetes', 'https://kube.example.com', $2, $3) RETURNING id`, name, credential, namespace))
}

// group makes an ingress gateway group with its graph node in the global scope, as its store does.
func (e *env) group(t *testing.T, name string) ingressgatewaygroupid.IngressGatewayGroupID {
	t.Helper()
	return e.node(t, e.id(t, `INSERT INTO ingress_gateway_groups (name, purpose, network) VALUES ($1, 'public', 'external') RETURNING id`, name))
}

// node makes the graph node of the ingress gateway group of the row.
func (e *env) node(t *testing.T, row uuid.UUID) ingressgatewaygroupid.IngressGatewayGroupID {
	t.Helper()
	id := entity.NewID[ingressgatewaygroupid.Kind](row)
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	err = dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id.Runtime(), []entity.RuntimeID{singletons.Global})
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// target is the ingress gateway group and the execution environment an input names.
type target struct {
	group   ingressgatewaygroupid.IngressGatewayGroupID
	cluster entity.ExecutionEnvironmentID
}

// input is a valid input of a kubernetes ingress gateway with the Gateway backend-ai/name.
func input(to target, name string) ingressgateway.CreateInput {
	return ingressgateway.CreateInput{
		IngressGatewayGroupID: to.group, ExecutionEnvironmentID: to.cluster, Kind: string(ingressgateway.KindKubernetes),
		Gateway: &ingressgateway.Gateway{Namespace: "backend-ai", Name: name},
	}
}
