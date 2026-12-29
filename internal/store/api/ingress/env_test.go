package ingressstore_test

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
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	ingressstore "github.com/lablup/backend.ai/internal/store/api/ingress"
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
	store    *ingressstore.Store
	registry *ingress.Registry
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
	registry, err := ingress.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	rec := &auditEntries{}
	store, err := ingressstore.New(ingressstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     rec,
		Graph:     graph.New(),
		Positions: writepos.New(),
		Registry:  registry,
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

func (e *env) group(t *testing.T, name string) ingressgroupid.IngressGroupID {
	t.Helper()
	return entity.NewID[ingressgroupid.Kind](e.id(t, `INSERT INTO ingress_groups (name, purpose, network) VALUES ($1, 'public', 'external') RETURNING id`, name))
}

// target is the ingress group and the execution environment an input names.
type target struct {
	group   ingressgroupid.IngressGroupID
	cluster entity.ExecutionEnvironmentID
}

// input is a valid input of a kubernetes ingress with the Gateway backend-ai/name.
func input(to target, name string) ingress.CreateInput {
	return ingress.CreateInput{
		IngressGroupID: to.group, ExecutionEnvironmentID: to.cluster, Kind: string(ingress.KindKubernetes),
		Gateway: &ingress.Gateway{Namespace: "backend-ai", Name: name},
	}
}
