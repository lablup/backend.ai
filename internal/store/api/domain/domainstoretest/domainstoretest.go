// Package domainstoretest builds the domain store on a test database for the tests of the
// API layers. The gate is the real one: a superadmin passes and a user with no role
// preset is refused. The audit record is dropped.
package domainstoretest

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	domainstore "github.com/lablup/backend.ai/internal/store/api/domain"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// dropWake drops the wake-up notification.
type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

// Env is a domain store on a test database with the contexts of two callers.
type Env struct {
	Pool  *pgxpool.Pool
	Store *domainstore.Store
	// Admin is a context of a superadmin and User a context of a user with no permission.
	Admin context.Context
	User  context.Context
}

// New builds the store on pool, which dbtest.New returns.
func New(t *testing.T, pool *pgxpool.Pool) *Env {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := domainstore.New(domainstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Env{Pool: pool, Store: store, Admin: UserContext(rbac.Superadmin), User: UserContext(rbac.User)}
}

// UserContext returns a context of a request by a new user with the system role.
func UserContext(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

// Create makes a domain as the superadmin.
func (e *Env) Create(t *testing.T, name string) domain.Domain {
	t.Helper()
	n, err := entity.ParseDomainName(name)
	if err != nil {
		t.Fatalf("name %s: %v", name, err)
	}
	d, err := e.Store.Create(e.Admin, domain.CreateInput{Name: n})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return d
}

// Registry makes a container registry server with a namespace and the permission graph node of
// the namespace, for a relation. It returns the namespace.
func (e *Env) Registry(t *testing.T, name string) entity.ContainerRegistryNamespaceID {
	t.Helper()
	var id uuid.UUID
	err := e.Pool.QueryRow(t.Context(),
		`WITH s AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id) INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM s RETURNING id`, name, "https://"+name+".example.com").Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	reg := entity.NewID[entity.ContainerRegistryNamespaceKind](id)
	tx, err := e.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, reg.Runtime()); err != nil {
		t.Fatalf("provision the node of registry %s: %v", name, err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return reg
}
