package sessionprofilestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	sessionprofilestore "github.com/lablup/backend.ai/internal/store/api/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type dropWake struct{}

func (dropWake) Notify(entity.Type) {}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	store       *sessionprofilestore.Store
	pool        *pgxpool.Pool
	admin, user context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sessionprofilestore.New(sessionprofilestore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     dropAudit{},
		Graph:     graph.New(),
		History:   history.New(),
		Positions: writepos.New(),
		Wakeup:    dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func isKind(err error, want errcode.Kind) bool {
	k, ok := errcode.KindOf(err)
	return ok && k == want
}

func TestCreateWithImageAndResourcesAndGet(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('cpu', 'count') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	var imageUUID uuid.UUID
	err := e.pool.QueryRow(t.Context(), `WITH s AS (INSERT INTO container_registries (registry_name, url, type) VALUES ('profile-registry', 'https://profile-registry.example.com', 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM s RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT 'python', 'registry.example.com', 'lib', 'python', 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n RETURNING id`).Scan(&imageUUID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: "p1", Kernel: sessionprofile.KernelInput{
		ImageID:   &imageUUID,
		Resources: []sessionprofile.Slot{{SlotName: "cpu", Quantity: "2"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, v.ID)
	if err != nil || len(got.Kernel.Resources) != 1 || got.Kernel.Resources[0].SlotName != "cpu" {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	if got.Kernel.ImageID == nil || *got.Kernel.ImageID != imageUUID {
		t.Errorf("image = %v, want %v", got.Kernel.ImageID, imageUUID)
	}
}

func TestCreateWithAnUnknownImageIsInvalidInput(t *testing.T) {
	e := newEnv(t)
	missing := uuid.Must(uuid.NewV7())
	_, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: "p", Kernel: sessionprofile.KernelInput{ImageID: &missing}})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("err = %v, want InvalidInput", err)
	}
}

func TestWritesNeedTheGlobalPermission(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.user, sessionprofile.CreateInput{Name: "by-user"}); !isKind(err, errcode.Forbidden) {
		t.Errorf("create by a user with no permission = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, sessionprofile.SearchInput{}); !isKind(err, errcode.Forbidden) {
		t.Errorf("search by a user with no permission = %v, want Forbidden", err)
	}
}

func TestUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: "before"})
	if err != nil {
		t.Fatal(err)
	}
	name := "after"
	got, err := e.store.Update(e.admin, v.ID, sessionprofile.UpdateInput{Name: &name})
	if err != nil || got.Name != "after" {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if _, err := e.store.Purge(e.admin, v.ID); err != nil {
		t.Fatalf("Purge() = %v", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := sessionprofilestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
