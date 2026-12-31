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
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionprofile"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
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
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   dropWake{},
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

func TestUpdateAndPurgeNeedTheIDPermission(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: "guarded"})
	if err != nil {
		t.Fatal(err)
	}
	name := "renamed"
	if _, err := e.store.Update(e.user, v.ID, sessionprofile.UpdateInput{Name: &name}); !isKind(err, errcode.Forbidden) {
		t.Errorf("update by a user with no permission = %v, want Forbidden", err)
	}
	if _, err := e.store.Purge(e.user, v.ID); !isKind(err, errcode.Forbidden) {
		t.Errorf("purge by a user with no permission = %v, want Forbidden", err)
	}
	denied, err := e.store.PartialBulkUpdate(e.user, []sessionprofile.UpdateItem{{ID: v.ID, Input: sessionprofile.UpdateInput{Name: &name}}})
	if err != nil || len(denied.Successes) != 0 || len(denied.Failed) != 1 || !isKind(denied.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("partial bulk update by a user with no permission = %+v, %v, want one Forbidden failure", denied, err)
	}
	if _, err := e.store.Get(e.admin, v.ID); err != nil {
		t.Errorf("Get() after the denied writes = %v", err)
	}
}

func TestPartialBulkUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	a, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: "b"})
	if err != nil {
		t.Fatal(err)
	}
	name := "b"
	res, err := e.store.PartialBulkUpdate(e.admin, []sessionprofile.UpdateItem{
		{ID: a.ID, Input: sessionprofile.UpdateInput{Name: &name}},
		{ID: b.ID, Input: sessionprofile.UpdateInput{Name: &name}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].ID != b.ID || len(res.Failed) != 1 || res.Failed[0].ID != a.ID || !isKind(res.Failed[0].Err, errcode.Conflict) {
		t.Fatalf("PartialBulkUpdate = %+v, want b updated and a a Conflict failure", res)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []entity.SessionProfileID{a.ID, b.ID})
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
	if _, err := e.store.Get(e.admin, a.ID); !isKind(err, errcode.NotFound) {
		t.Errorf("Get() after the purge = %v, want NotFound", err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := sessionprofilestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestSearchNegationsKeepTheProfilesWithoutAContainerUID(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"uid-set", "uid-none"} {
		if _, err := e.store.Create(e.admin, sessionprofile.CreateInput{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE session_profiles SET container_uid = 1000 WHERE name = 'uid-set'`); err != nil {
		t.Fatal(err)
	}
	uid := int64(1000)
	for name, c := range map[string]struct {
		filter query.IntFilter
		want   string
	}{
		"equals":     {query.IntFilter{Equals: &uid}, "uid-set"},
		"not equals": {query.IntFilter{NotEquals: &uid}, "uid-none"},
		"not in":     {query.IntFilter{NotIn: []int64{uid}}, "uid-none"},
	} {
		res, err := e.store.GlobalSearch(e.admin, sessionprofile.SearchInput{Filter: sessionprofile.Filter{ContainerUID: &c.filter}})
		if err != nil || len(res.Items) != 1 || res.Items[0].Name != c.want {
			t.Errorf("%s: search = %+v, %v, want %s", name, res.Items, err, c.want)
		}
	}
}
