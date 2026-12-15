package userstore_test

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
	"github.com/lablup/backend.ai/internal/domain/user"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type wake struct{}

func (wake) Notify(entity.Type) {}

type env struct {
	pool  *pgxpool.Pool
	admin context.Context
	store *userstore.Store
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := userstore.New(userstore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     audit.New(),
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    wake{},
		Hasher:    userstore.PBKDF2Hasher{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{pool: pool, admin: adminCtx(), store: s}
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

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

func TestCreateWithoutAPasswordMakesAPersonalProjectOwnedByTheUser(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	name := "u" + suffix()
	u, err := e.store.Create(e.admin, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.Password != nil {
		t.Fatalf("password = %v, want nil", u.Password)
	}
	n := e.count(t, `SELECT count(*) FROM projects WHERE creator_id = $1 AND type = 'personal' AND name = $2 AND domain_id = $3`, u.ID.UUID(), name, d.UUID())
	if n != 1 {
		t.Fatalf("personal projects = %d, want 1", n)
	}
	var project uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, u.ID.UUID()).Scan(&project); err != nil {
		t.Fatal(err)
	}
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	reached, err := graph.New().Reached(t.Context(), tx, entity.NewID[entity.ProjectKind](project).Runtime(), []entity.RuntimeID{u.ID.Runtime()})
	if err != nil || len(reached) != 1 {
		t.Fatalf("the personal project reaches the user = %v, %v", reached, err)
	}
}

func TestCreateRejectsAProjectOfAnotherDomain(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	other := newDomain(t, e.pool)
	var project uuid.UUID
	err := e.pool.QueryRow(t.Context(), `INSERT INTO projects (domain_id, name, type, state, resource_policy_id, storage_policy_id)
		SELECT $1, 'p'||$2::text, 'general', 'ready', (SELECT id FROM resource_policies WHERE is_project_default), (SELECT id FROM storage_policies WHERE is_project_default) RETURNING id`, other.UUID(), suffix()).Scan(&project)
	if err != nil {
		t.Fatal(err)
	}
	name := "u" + suffix()
	_, err = e.store.Create(e.admin, user.CreateInput{
		DomainID: d, Email: name + "@example.com", Username: name, Role: user.RoleUser, IsActive: true,
		ProjectIDs: []entity.ProjectID{entity.NewID[entity.ProjectKind](project)},
	})
	var ec *errcode.Error
	if !errorsAs(err, &ec) || ec.Code() != "project_create_bad-request" {
		t.Fatalf("err = %v, want project_create_bad-request", err)
	}
	if n := e.count(t, `SELECT count(*) FROM users WHERE username = $1`, name); n != 0 {
		t.Fatalf("the user was created %d times", n)
	}
}

func errorsAs(err error, target **errcode.Error) bool { return errors.As(err, target) }
