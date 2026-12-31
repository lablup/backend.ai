package storagenamespacestore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagenamespacestore "github.com/lablup/backend.ai/internal/store/api/storagenamespace"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

type env struct {
	store       *storagenamespacestore.Store
	global      entity.RuntimeID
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
	reg, err := artifactstorage.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	store, err := storagenamespacestore.New(storagenamespacestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		Registry: reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, global: singletons.Global, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// storage inserts an artifact storage of the type with the settings and its node in the graph.
func (e env) storage(t *testing.T, name string, typ entityext.Name, settings string) entity.ArtifactStorageID {
	t.Helper()
	var raw uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO artifact_storages (name, type, settings, storage_proxy_name) VALUES ($1, $2, $3::jsonb, 'proxy') RETURNING id`,
		name, string(typ), settings).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	id := entity.NewID[entity.ArtifactStorageKind](raw)
	if err := dbtest.InTx(t, e.pool, func(tx pgx.Tx) error {
		return graph.New().ProvisionIn(t.Context(), tx, id.Runtime(), []entity.RuntimeID{e.global})
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e env) objectStorage(t *testing.T, name string) entity.ArtifactStorageID {
	t.Helper()
	return e.storage(t, name, artifactstorage.ObjectStorage, `{"endpoint":"https://s3.example.com"}`)
}

func (e env) vfsStorage(t *testing.T, name string) entity.ArtifactStorageID {
	t.Helper()
	return e.storage(t, name, artifactstorage.VFSStorage, `{"base_path":"/data/models"}`)
}

func TestCreateGetPurge(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	storage := e.objectStorage(t, "object")
	v, err := s.Create(admin, storagenamespace.CreateInput{ArtifactStorageID: storage, Namespace: "bucket"})
	if err != nil || v.Namespace != "bucket" || v.ArtifactStorageID != storage {
		t.Fatalf("Create() = %+v, %v", v, err)
	}
	if _, err := s.Create(admin, storagenamespace.CreateInput{ArtifactStorageID: storage, Namespace: "bucket"}); err == nil {
		t.Error("a namespace the storage has is a conflict")
	}
	if _, err := s.Create(user, storagenamespace.CreateInput{ArtifactStorageID: storage, Namespace: "by-user"}); err == nil {
		t.Error("a user with no permission cannot create")
	}
	got, err := s.Get(admin, v.ID)
	if err != nil || got.ID != v.ID {
		t.Errorf("Get() = %+v, %v", got, err)
	}
	if _, err := s.Purge(admin, v.ID); err != nil {
		t.Errorf("Purge() = %v", err)
	}
	if _, err := s.Get(admin, v.ID); err == nil {
		t.Error("a purged namespace is not found")
	}
}

func TestCreateFollowsTheStorageType(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	object := e.objectStorage(t, "object")
	vfs := e.vfsStorage(t, "vfs")
	for _, c := range []struct {
		storage   entity.ArtifactStorageID
		namespace string
		ok        bool
	}{
		{object, "", false},
		{object, "bucket", true},
		{vfs, "team/a", true},
		{vfs, "/etc", false},
		{vfs, "../x", false},
	} {
		_, err := s.Create(admin, storagenamespace.CreateInput{ArtifactStorageID: c.storage, Namespace: c.namespace})
		if (err == nil) != c.ok {
			t.Errorf("Create(%v, %q) = %v, want ok=%v", c.storage, c.namespace, err, c.ok)
		}
	}
	missing := entity.NewID[entity.ArtifactStorageKind](uuid.Must(uuid.NewV7()))
	_, err := s.Create(admin, storagenamespace.CreateInput{ArtifactStorageID: missing, Namespace: "x"})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Errorf("a storage that does not exist: kind = %v, want NotFound", k)
	}
}

func TestListUnderStorages(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	a := e.objectStorage(t, "a")
	b := e.objectStorage(t, "b")
	for _, n := range []struct {
		storage entity.ArtifactStorageID
		name    string
	}{{a, "a1"}, {a, "a2"}, {b, "b1"}} {
		if _, err := s.Create(admin, storagenamespace.CreateInput{ArtifactStorageID: n.storage, Namespace: n.name}); err != nil {
			t.Fatal(err)
		}
	}
	one := 1
	lists, err := s.ListUnderStorages(admin, storagenamespace.ListInput{
		Storages: []entity.ArtifactStorageID{a, b},
		Page:     query.Page{Limit: &one},
	})
	if err != nil || len(lists) != 2 {
		t.Fatalf("ListUnderStorages() = %+v, %v", lists, err)
	}
	for _, l := range lists {
		want := 1
		if l.StorageID == a {
			want = 2
		}
		if len(l.Page.Items) != 1 || l.Page.Total != want {
			t.Errorf("list of %v = %d items, total %d; want 1 item, total %d", l.StorageID, len(l.Page.Items), l.Page.Total, want)
		}
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := storagenamespacestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
