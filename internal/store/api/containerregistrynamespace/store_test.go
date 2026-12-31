package namespacestore_test

import (
	"bytes"
	"context"
	"net/netip"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/secret"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	namespacestore "github.com/lablup/backend.ai/internal/store/api/containerregistrynamespace"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// auditLog keeps the audit entries of the writes.
type auditLog struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (a *auditLog) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

// reset forgets the entries so far, so a test counts the ones its own steps write.
func (a *auditLog) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = nil
}

func (a *auditLog) actions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.entries))
	for i, e := range a.entries {
		out[i] = e.Operation.ActionName
	}
	return out
}

func (a *auditLog) descriptions() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]string, len(a.entries))
	for i, e := range a.entries {
		out[i] = e.Description
	}
	return out
}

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
	store        *namespacestore.Store
	audits       *auditLog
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
	audits := &auditLog{}
	secrets, err := secret.NewPool(nil, secret.ProviderPlain)
	if err != nil {
		t.Fatal(err)
	}
	store, err := namespacestore.New(namespacestore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: audits, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
		Random:   bytes.NewReader(bytes.Repeat([]byte{7}, 1024)),
		Secrets:  secrets,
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
	return env{store: store, audits: audits, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), requestPurge: requestPurge}
}

// newServer inserts a ready container registry server row.
func (e env) newServer(t *testing.T, name string) entity.ContainerRegistryID {
	t.Helper()
	return e.newServerOfType(t, name, "harbor2")
}

// newServerOfType inserts a ready container registry server row of the type.
func (e env) newServerOfType(t *testing.T, name, typ string) entity.ContainerRegistryID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO container_registries (registry_name, url, type, settings, ssl_verify) VALUES ($1, $2, $3, '{}', true) RETURNING id`,
		name, "https://"+name, typ).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ContainerRegistryKind](id)
}

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	srv := e.newServer(t, "cr.example.com")
	v, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: "library"})
	if err != nil {
		t.Fatal(err)
	}
	if !v.IsGlobal || v.HasWebhookSecret || v.State != lifecycle.StateReady || v.DesiredState != lifecycle.NoRequest {
		t.Errorf("created = %+v", v)
	}
	got, err := s.Get(admin, v.ID)
	if err != nil || got.ID != v.ID || got.RegistryID != srv {
		t.Errorf("Get() = %+v, %v", got, err)
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	s, admin, user, requestPurge := e.store, e.admin, e.user, e.requestPurge
	srv := e.newServer(t, "cr.example.com")
	if _, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: "library"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: "library"}); err == nil {
		t.Error("a namespace the server has is a conflict")
	}
	missing := entity.NewID[entity.ContainerRegistryKind](uuid.Must(uuid.NewV7()))
	if _, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: missing, Namespace: "x"}); err == nil {
		t.Error("a server that does not exist is not found")
	} else if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Errorf("kind = %v, want NotFound", k)
	}
	if _, err := s.Create(user, registrynamespace.CreateInput{RegistryID: srv, Namespace: "by-user"}); err == nil {
		t.Error("a user with no permission cannot create")
	}
	requestPurge(srv)
	if _, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: "late"}); err == nil {
		t.Error("a server whose purge is requested is a conflict")
	} else if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("kind = %v, want Conflict", k)
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	srv := e.newServer(t, "cr.example.com")
	v, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: "before"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(admin, v.ID, registrynamespace.UpdateInput{Namespace: patch.Set("after")})
	if err != nil || got.Namespace != "after" || !got.IsGlobal {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	got, err = s.UpdateIsGlobal(admin, v.ID, registrynamespace.IsGlobalInput{IsGlobal: false})
	if err != nil || got.IsGlobal || got.Namespace != "after" {
		t.Fatalf("UpdateIsGlobal() = %+v, %v", got, err)
	}
	if _, err := s.Update(user, v.ID, registrynamespace.UpdateInput{Namespace: patch.Set("x")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
}

func TestSearchReturnsTheReadyNamespacesByDefault(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	srv := e.newServer(t, "cr.example.com")
	for _, n := range []string{"a", "b"} {
		if _, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: n}); err != nil {
			t.Fatal(err)
		}
	}
	id := srv.UUID()
	in := registrynamespace.SearchInput{Filter: registrynamespace.Filter{RegistryID: &query.UUIDFilter{Equals: &id}}}
	res, err := s.GlobalSearch(admin, in)
	if err != nil || res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("GlobalSearch() = %+v, %v", res, err)
	}
	agg, err := s.GlobalAggregate(admin, registrynamespace.AggregateInput{
		Filter:  in.Filter,
		GroupBy: []query.Group[registrynamespace.GroupField]{{Field: registrynamespace.GroupRegistryID}},
	})
	if err != nil || agg.Total.Count != 2 || len(agg.Groups) != 1 {
		t.Fatalf("GlobalAggregate() = %+v, %v", agg, err)
	}
	if _, err := s.GlobalSearch(user, in); err == nil {
		t.Error("a user with no permission cannot search")
	}
}

func TestAggregateGroupsAndOrdersByIsGlobal(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	srv := e.newServer(t, "cr.example.com")
	for _, n := range []string{"a", "b", "c"} {
		v, err := s.Create(admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: n})
		if err != nil {
			t.Fatal(err)
		}
		if n == "c" {
			if _, err := s.UpdateIsGlobal(admin, v.ID, registrynamespace.IsGlobalInput{IsGlobal: false}); err != nil {
				t.Fatal(err)
			}
		}
	}
	id := srv.UUID()
	agg, err := s.GlobalAggregate(admin, registrynamespace.AggregateInput{
		Filter:  registrynamespace.Filter{RegistryID: &query.UUIDFilter{Equals: &id}},
		GroupBy: []query.Group[registrynamespace.GroupField]{{Field: registrynamespace.GroupIsGlobal}},
		Order:   []query.Order[registrynamespace.AggregatePart]{{Field: registrynamespace.PartIsGlobal, Direction: query.Desc}},
	})
	if err != nil || len(agg.Groups) != 2 {
		t.Fatalf("GlobalAggregate() = %+v, %v", agg, err)
	}
	first, second := agg.Groups[0], agg.Groups[1]
	if first.Keys[0].Bool == nil || !*first.Keys[0].Bool || first.Values.Count != 2 ||
		second.Keys[0].Bool == nil || *second.Keys[0].Bool || second.Values.Count != 1 {
		t.Errorf("groups = %+v", agg.Groups)
	}
}

func TestCreateUnderAPurgingServerIsAConflict(t *testing.T) {
	e := newEnv(t)
	srv := e.newServer(t, "cr.example.com")
	if _, err := e.pool.Exec(t.Context(), `UPDATE container_registries SET desired_state = 'purged', state = 'purging' WHERE id = $1`, srv.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: srv, Namespace: "late"})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("err = %v, want Conflict", err)
	}
}

func TestTypeRules(t *testing.T) {
	e := newEnv(t)
	local := e.newServerOfType(t, "local.example.com", "local")
	if _, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: local, Namespace: "library"}); err == nil {
		t.Error("a local registry takes only the empty namespace")
	} else if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("kind = %v, want InvalidInput", k)
	}
	if _, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: local, Namespace: ""}); err != nil {
		t.Errorf("the empty namespace of a local registry: %v", err)
	}
	gh := e.newServerOfType(t, "ghcr.example.com", "github")
	if _, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: gh, Namespace: "me"}); err == nil {
		t.Error("a github namespace needs owner_kind")
	}
	settings, err := entityext.NewSettings([]byte(`{"owner_kind":"users"}`))
	if err != nil {
		t.Fatal(err)
	}
	v, err := e.store.Create(e.admin, registrynamespace.CreateInput{RegistryID: gh, Namespace: "me", Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	bad, err := entityext.NewSettings([]byte(`{"owner_kind":"teams"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, v.ID, registrynamespace.UpdateInput{Settings: patch.Set(bad)}); err == nil {
		t.Error("an owner_kind that is not users or orgs is invalid input")
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := namespacestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
