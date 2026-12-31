package storagebackendstore_test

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
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	storagebackendstore "github.com/lablup/backend.ai/internal/store/api/storagebackend"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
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
	store       *storagebackendstore.Store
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
	store, err := storagebackendstore.New(storagebackendstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// seed inserts a backend type and a backend of it.
func (e env) seed(t *testing.T, typeName, backendName string) (entity.StorageBackendTypeID, entity.StorageBackendID) {
	t.Helper()
	var typeID, backendID uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO storage_backend_types (name, capabilities) VALUES ($1, '{vfolder,quota}') RETURNING id`, typeName).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO storage_backends (name, storage_backend_type_id) VALUES ($1, $2) RETURNING id`, backendName, typeID).Scan(&backendID); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.StorageBackendTypeKind](typeID), entity.NewID[entity.StorageBackendKind](backendID)
}

func TestReadBackendsAndTypes(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	typeID, backendID := e.seed(t, "vfs", "main")
	got, err := s.Get(admin, backendID)
	if err != nil || got.Name != "main" || got.StorageBackendTypeID != typeID {
		t.Fatalf("Get() = %+v, %v", got, err)
	}
	gotType, err := s.GetType(admin, typeID)
	if err != nil || gotType.Name != "vfs" || len(gotType.Capabilities) != 2 {
		t.Fatalf("GetType() = %+v, %v", gotType, err)
	}
	res, err := s.GlobalSearch(admin, storagebackend.SearchInput{})
	if err != nil || res.Total != 1 {
		t.Errorf("GlobalSearch() = %+v, %v", res, err)
	}
	types, err := s.SearchTypes(admin, storagebackend.TypeSearchInput{})
	if err != nil || types.Total != 1 {
		t.Errorf("SearchTypes() = %+v, %v", types, err)
	}
	bulk, err := s.BulkGet(admin, []entity.StorageBackendID{backendID, entity.NewID[entity.StorageBackendKind](uuid.Must(uuid.NewV7()))})
	if err != nil || len(bulk.Successes) != 1 || len(bulk.Failed) != 1 {
		t.Errorf("BulkGet() = %+v, %v", bulk, err)
	}
	if _, err := s.GlobalSearch(user, storagebackend.SearchInput{}); err == nil {
		t.Error("a user with no permission cannot search")
	}
	_, err = s.Get(admin, entity.NewID[entity.StorageBackendKind](uuid.Must(uuid.NewV7())))
	if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Errorf("a backend that does not exist: kind = %v, want NotFound", k)
	}
}

func TestSearchByName(t *testing.T) {
	e := newEnv(t)
	e.seed(t, "vfs", "alpha")
	e.seed(t, "ceph", "beta")
	name := &query.StringFilter{Equals: new("beta")}
	res, err := e.store.GlobalSearch(e.admin, storagebackend.SearchInput{Filter: storagebackend.Filter{Name: name}})
	if err != nil || res.Total != 1 || res.Items[0].Name != "beta" {
		t.Errorf("GlobalSearch() = %+v, %v", res, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := storagebackendstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	typeSpec, typeOrders := storagebackendstore.TypeSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, typeSpec, typeOrders)
}
