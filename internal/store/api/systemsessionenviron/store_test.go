package systemsessionenvironstore_test

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	systemsessionenvironstore "github.com/lablup/backend.ai/internal/store/api/systemsessionenviron"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool  *pgxpool.Pool
	store *systemsessionenvironstore.Store
	admin context.Context
	// reader holds a role with READ on the environs in the public scope.
	reader context.Context
	// user holds no role.
	user context.Context
}

func userCtx(role rbac.SystemRole) (context.Context, entity.UserID) {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	id := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), id
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	gate := rbacstore.NewGate(rbacstore.NewReader(), singletons)
	s, err := systemsessionenvironstore.New(systemsessionenvironstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: gate, Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, store: s}
	e.admin, _ = userCtx(rbac.Superadmin)
	var reader entity.UserID
	e.reader, reader = userCtx(rbac.User)
	e.user, _ = userCtx(rbac.User)
	grantPublicRead(t, pool, gate.PublicID(), reader)
	return e
}

// grantPublicRead gives the user a role of the public scope with READ on the environs. The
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
		role, string(systemsessionenviron.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
}

func (e *env) public(t *testing.T, key string) systemsessionenviron.SystemSessionEnviron {
	t.Helper()
	v, err := e.store.PublicCreate(e.admin, systemsessionenviron.PublicInput{Key: key, ValueSource: systemsessionenviron.SourceSessionID})
	if err != nil {
		t.Fatalf("create %s: %v", key, err)
	}
	return v
}

func TestANormalUserReadsAPublicEnviron(t *testing.T) {
	e := newEnv(t)
	v := e.public(t, "BACKENDAI_SESSION_ID")
	if v.ScopeType != systemsessionenviron.ScopePublic || v.ScopeID != nil || v.State != lifecycle.StateReady {
		t.Fatalf("created = %+v, want a public ready environ with no scope id", v)
	}
	got, err := e.store.Get(e.reader, v.ID)
	if err != nil || got.ID != v.ID {
		t.Fatalf("get by a reader = %+v, %v", got, err)
	}
	res, err := e.store.PublicSearch(e.reader, systemsessionenviron.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != v.ID {
		t.Fatalf("public search by a reader = %+v, %v", res.Items, err)
	}
	if _, err := e.store.PublicSearch(e.user, systemsessionenviron.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("public search by an account with no role = %v, want Forbidden", err)
	}
	if _, err := e.store.PublicCreate(e.reader, systemsessionenviron.PublicInput{Key: "X", ValueSource: systemsessionenviron.SourceUserName}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("public create by a reader = %v, want Forbidden", err)
	}
}

func TestKeyIsOnePerScopeAndDeletedRowsCount(t *testing.T) {
	e := newEnv(t)
	v := e.public(t, "DUP")
	if _, err := e.store.PublicCreate(e.admin, systemsessionenviron.PublicInput{Key: "DUP", ValueSource: systemsessionenviron.SourceUserName}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a key in use = %v, want Conflict", err)
	}
	if _, err := e.store.SoftDelete(e.admin, v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.PublicCreate(e.admin, systemsessionenviron.PublicInput{Key: "DUP", ValueSource: systemsessionenviron.SourceUserName}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a key of a deleted row = %v, want Conflict", err)
	}
}

func TestDeleteRestoreUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	v := e.public(t, "FIRST")
	key := "SECOND"
	if got, err := e.store.Update(e.admin, v.ID, systemsessionenviron.UpdateInput{Key: &key}); err != nil || got.Key != key {
		t.Fatalf("update = %+v, %v", got, err)
	}
	deleted, err := e.store.SoftDelete(e.admin, v.ID)
	if err != nil || deleted.State != lifecycle.StateDeleted || deleted.DeletedAt == nil {
		t.Fatalf("soft delete = %+v, %v", deleted, err)
	}
	if got, err := e.store.Get(e.admin, v.ID); err != nil || got.State != lifecycle.StateDeleted {
		t.Fatalf("get of a deleted row = %+v, %v", got, err)
	}
	other := "THIRD"
	if _, err := e.store.Update(e.admin, v.ID, systemsessionenviron.UpdateInput{Key: &other}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("update of a deleted row = %v, want Conflict", err)
	}
	if got, err := e.store.Restore(e.admin, v.ID); err != nil || got.State != lifecycle.StateReady || got.DeletedAt != nil {
		t.Fatalf("restore = %+v, %v", got, err)
	}
	if _, err := e.store.Purge(e.admin, v.ID); err != nil {
		t.Fatalf("purge of a ready row: %v", err)
	}
	if _, err := e.store.Get(e.admin, v.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("get after the purge = %v, want NotFound", err)
	}
}

func TestSearchReadsReadyRowsUnlessAskedForState(t *testing.T) {
	e := newEnv(t)
	kept := e.public(t, "KEPT")
	gone := e.public(t, "GONE")
	if _, err := e.store.SoftDelete(e.admin, gone.ID); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.GlobalSearch(e.admin, systemsessionenviron.SearchInput{})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != kept.ID {
		t.Fatalf("search with no state = %+v, %v; want the ready row", res.Items, err)
	}
	state := lifecycle.StateDeleted
	res, err = e.store.GlobalSearch(e.admin, systemsessionenviron.SearchInput{Filter: systemsessionenviron.Filter{State: &query.EnumFilter[lifecycle.State]{Equals: &state}}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != gone.ID {
		t.Fatalf("search for deleted = %+v, %v; want the deleted row", res.Items, err)
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t)
	e.public(t, "INDEXED")
	spec, orders := systemsessionenvironstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
