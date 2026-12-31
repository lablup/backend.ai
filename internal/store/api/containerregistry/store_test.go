package registrystore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	registrystore "github.com/lablup/backend.ai/internal/store/api/containerregistry"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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
	store        *registrystore.Store
	pool         *pgxpool.Pool
	admin, user  context.Context
	requestPurge func(id entity.ContainerRegistryID)
}

func newEnv(t *testing.T) env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	store, err := registrystore.New(registrystore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	requestPurge := func(id entity.ContainerRegistryID) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), `UPDATE container_registries SET desired_state = 'purged' WHERE id = $1`, id.UUID()); err != nil {
			t.Fatal(err)
		}
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), requestPurge: requestPurge}
}

func newInput(name string) containerregistry.CreateInput {
	return containerregistry.CreateInput{RegistryName: name, URL: "https://" + name, Type: "harbor2"}
}

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	v, err := s.Create(admin, newInput("cr.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if !v.SslVerify || v.State != lifecycle.StateReady || v.DesiredState != lifecycle.NoRequest || string(v.Settings.JSON()) != "{}" {
		t.Errorf("created = %+v", v)
	}
	got, err := s.Get(admin, v.ID)
	if err != nil || got.ID != v.ID || got.RegistryName != "cr.example.com" {
		t.Errorf("Get() = %+v, %v", got, err)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	if _, err := s.Create(admin, newInput("taken")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(admin, newInput("taken")); err == nil {
		t.Error("a registry_name another server has is a conflict")
	}
	bad := newInput("bad")
	bad.Type = "quay"
	if _, err := s.Create(admin, bad); err == nil {
		t.Error("an unknown type is invalid input")
	}
	if _, err := s.Create(user, newInput("by-user")); err == nil {
		t.Error("a user with no permission cannot create")
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	s, admin, user, requestPurge := e.store, e.admin, e.user, e.requestPurge
	v, err := s.Create(admin, newInput("before"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(admin, v.ID, containerregistry.UpdateInput{RegistryName: patch.Set("after"), SslVerify: patch.Set(false)})
	if err != nil || got.RegistryName != "after" || got.SslVerify || got.URL != v.URL {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if _, err := s.Update(user, v.ID, containerregistry.UpdateInput{URL: patch.Set("https://x")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
	requestPurge(v.ID)
	if _, err := s.Update(admin, v.ID, containerregistry.UpdateInput{URL: patch.Set("https://x")}); err == nil {
		t.Error("a server whose purge is requested is a conflict")
	}
}

func TestSearchReturnsTheReadyServersByDefault(t *testing.T) {
	e := newEnv(t)
	s, admin, user, requestPurge := e.store, e.admin, e.user, e.requestPurge
	a, err := s.Create(admin, newInput("a.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Create(admin, newInput("b.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	requestPurge(b.ID)
	if _, err := e.pool.Exec(t.Context(), `UPDATE container_registries SET state = 'purging' WHERE id = $1`, b.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	res, err := s.GlobalSearch(admin, containerregistry.SearchInput{})
	if err != nil || res.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != a.ID {
		t.Fatalf("GlobalSearch() = %+v, %v", res, err)
	}
	agg, err := s.GlobalAggregate(admin, containerregistry.AggregateInput{
		GroupBy: []query.Group[containerregistry.GroupField]{{Field: containerregistry.GroupType}},
	})
	if err != nil || agg.Total.Count != 1 || len(agg.Groups) != 1 {
		t.Fatalf("GlobalAggregate() = %+v, %v", agg, err)
	}
	if _, err := s.GlobalSearch(user, containerregistry.SearchInput{}); err == nil {
		t.Error("a user with no permission cannot search")
	}
	if _, err := s.Get(admin, entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7()))); err == nil {
		t.Error("a server that does not exist is not found")
	} else if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Errorf("kind = %v, want NotFound", k)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := registrystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
