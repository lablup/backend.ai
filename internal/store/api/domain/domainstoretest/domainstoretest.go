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
	globalID, err := rbacstore.LoadGlobalID(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := domainstore.New(domainstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), globalID),
		Audit:     dropAudit{},
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Env{Pool: pool, Store: store, Admin: Principal(rbac.Superadmin), User: Principal(rbac.User)}
}

// Principal returns a context of a new principal with the system role.
func Principal(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(user, user))
	return rbac.WithPrincipal(ctx, rbac.Principal{UserID: user, Role: role})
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

// Registry makes a container registry with its permission graph node, for a relation.
func (e *Env) Registry(t *testing.T, name string) entity.ContainerRegistryID {
	t.Helper()
	var id uuid.UUID
	err := e.Pool.QueryRow(t.Context(),
		`INSERT INTO container_registries (url, registry_name) VALUES ($1, $2) RETURNING id`, "https://"+name+".example.com", name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	reg := entity.NewID[entity.ContainerRegistryKind](id)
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
