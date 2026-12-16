package artifactregistrystore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactregistrystore "github.com/lablup/backend.ai/internal/store/api/artifactregistry"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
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
	store       *artifactregistrystore.Store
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
	exts, err := artifactregistry.NewExtensions()
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifactregistrystore.New(artifactregistrystore.Deps{
		Pools:      db.NewPools(pool, nil, nil, ""),
		Gate:       rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:      dropAudit{},
		Graph:      graph.New(),
		History:    history.New(),
		Positions:  writepos.New(),
		Wakeup:     dropWake{},
		Extensions: exts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func newInput(name string) artifactregistry.CreateInput {
	return artifactregistry.CreateInput{Name: name, Type: artifactregistry.Huggingface, URL: "https://" + name}
}

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("hf.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Get(e.admin, v.ID)
	if err != nil || got.ID != v.ID || got.Name != "hf.example.com" || got.Type != artifactregistry.Huggingface {
		t.Errorf("Get() = %+v, %v", got, err)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, newInput("taken")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, newInput("taken")); err == nil {
		t.Error("a name another registry has is a conflict")
	}
	bad := newInput("bad")
	bad.Type = "quay"
	if _, err := e.store.Create(e.admin, bad); err == nil {
		t.Error("an unknown type is invalid input")
	}
	reservoir := newInput("reservoir")
	reservoir.Type = artifactregistry.Reservoir
	if _, err := e.store.Create(e.admin, reservoir); err == nil {
		t.Error("a reservoir registry with no settings and no credential is invalid input")
	}
	if _, err := e.store.Create(e.user, newInput("by-user")); err == nil {
		t.Error("a user with no permission cannot create")
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("before"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.store.Update(e.admin, v.ID, artifactregistry.UpdateInput{Name: patch.Set("after")})
	if err != nil || got.Name != "after" || got.URL != v.URL {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if _, err := e.store.Update(e.user, v.ID, artifactregistry.UpdateInput{URL: patch.Set("https://x")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
}

func TestPurgeWithArtifactsIsConflict(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("has-artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO artifacts (type, name, registry_id) VALUES ('model', 'm', $1)`, v.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err = e.store.Purge(e.admin, v.ID)
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("Purge() kind = %v, %v, want Conflict", k, err)
	}
	empty, err := e.store.Create(e.admin, newInput("empty"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, empty.ID); err != nil {
		t.Errorf("Purge() of a registry with no artifact: %v", err)
	}
}

func TestRequestScan(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("scan-me"))
	if err != nil {
		t.Fatal(err)
	}
	in := artifactregistry.ScanInput{RegistryID: v.ID}
	scan, err := e.store.RequestScan(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if scan.State != artifactregistry.ScanPending || scan.DesiredState != artifactregistry.ScanDesiredSucceeded {
		t.Errorf("scan = %+v", scan)
	}
	_, err = e.store.RequestScan(e.admin, in)
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("second RequestScan() kind = %v, %v, want Conflict", k, err)
	}
	list, err := e.store.ListScans(e.admin, artifactregistry.ScanListInput{Registries: []entity.ArtifactRegistryID{v.ID}})
	if err != nil || len(list.Successes) != 1 || len(list.Successes[0].Page.Items) != 1 {
		t.Errorf("ListScans() = %+v, %v", list, err)
	}
	if _, err := e.store.RequestScan(e.user, in); err == nil {
		t.Error("a user with no permission cannot request a scan")
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := artifactregistrystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
