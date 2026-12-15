package projectstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	projectstore "github.com/lablup/backend.ai/internal/store/api/project"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// newDomain makes a domain and its permission graph node.
func newDomain(t *testing.T, pool *pgxpool.Pool) entity.DomainID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `INSERT INTO domains (name) VALUES ($1) RETURNING id`, "home-"+suffix()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](id)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if err := graph.New().ProvisionGlobal(t.Context(), tx, d.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return d
}

// adminCtx is the context of a request of a superadmin.
func adminCtx() context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.Superadmin}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func TestSoftDeleteOfAPersonalProjectIsAConflict(t *testing.T) {
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := projectstore.New(projectstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	d := newDomain(t, pool)
	var id uuid.UUID
	err = pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, resource_policy_id, storage_policy_id)
		SELECT $1, 'personal-'||$2::text, 'personal', 'ready', (SELECT id FROM resource_policies WHERE is_project_default), (SELECT id FROM storage_policies WHERE is_project_default) RETURNING id`,
		d.UUID(), suffix()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.SoftDelete(adminCtx(), entity.NewID[entity.ProjectKind](id))
	var ec *errcode.Error
	if !errors.As(err, &ec) || ec.Code() != "project_soft-delete_conflict" {
		t.Fatalf("err = %v, want project_soft-delete_conflict", err)
	}
}
