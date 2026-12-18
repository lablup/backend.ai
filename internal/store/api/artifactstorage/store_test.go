package artifactstoragestore_test

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactstoragestore "github.com/lablup/backend.ai/internal/store/api/artifactstorage"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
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
	store       *artifactstoragestore.Store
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
	store, err := artifactstoragestore.New(artifactstoragestore.Deps{
		Pools:     db.NewPools(pool, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:     dropAudit{},
		Graph:     graph.New(),
		Positions: writepos.New(),
		Registry:  reg,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func objectInput(name string) artifactstorage.CreateInput {
	return artifactstorage.CreateInput{
		Name: name, Type: string(artifactstorage.ObjectStorage), StorageProxyName: "proxy",
		Settings: json.RawMessage(`{"endpoint":"https://s3.example.com","region":"us-east-1"}`),
	}
}

func vfsInput(name string) artifactstorage.CreateInput {
	return artifactstorage.CreateInput{
		Name: name, Type: string(artifactstorage.VFSStorage), StorageProxyName: "proxy",
		Settings: json.RawMessage(`{"base_path":"/data/models"}`),
	}
}

func TestCreateAndSearchBothTypes(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	obj, err := s.Create(admin, objectInput("object"))
	if err != nil {
		t.Fatal(err)
	}
	vfs, err := s.Create(admin, vfsInput("vfs"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.GlobalSearch(admin, artifactstorage.SearchInput{})
	if err != nil || res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("GlobalSearch() = %+v, %v", res, err)
	}
	for _, v := range res.Items {
		if v.ID != obj.ID && v.ID != vfs.ID {
			t.Errorf("unexpected storage %v", v.ID)
		}
		if strings.Contains(strings.ToLower(string(v.Settings.JSON())), "secret") {
			t.Errorf("settings %s hold a secret value", v.Settings.JSON())
		}
	}
}

func TestCreateErrors(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	if _, err := s.Create(admin, objectInput("taken")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(admin, objectInput("taken")); err == nil {
		t.Error("a name another storage has is a conflict")
	}
	bad := objectInput("bad-settings")
	bad.Settings = json.RawMessage(`{"endpoint":"ftp://x"}`)
	if _, err := s.Create(admin, bad); err == nil {
		t.Error("invalid settings are invalid input")
	}
	unknown := objectInput("unknown-type")
	unknown.Type = "tape"
	if _, err := s.Create(admin, unknown); err == nil {
		t.Error("an unknown type is invalid input")
	}
	if _, err := s.Create(user, objectInput("by-user")); err == nil {
		t.Error("a user with no permission cannot create")
	}
	missing := objectInput("missing-credential")
	id := entity.NewID[entity.CredentialKind](uuid.Must(uuid.NewV7()))
	missing.CredentialID = &id
	if _, err := s.Create(admin, missing); err == nil {
		t.Error("a credential that does not exist is invalid input")
	}
	withCred := vfsInput("vfs-with-credential")
	withCred.CredentialID = &id
	if _, err := s.Create(admin, withCred); err == nil {
		t.Error("a vfs storage takes no credential")
	}
}

func TestUpdate(t *testing.T) {
	e := newEnv(t)
	s, admin, user := e.store, e.admin, e.user
	v, err := s.Create(admin, objectInput("before"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(admin, v.ID, artifactstorage.UpdateInput{
		Name:     patch.Set("after"),
		Settings: patch.Set(json.RawMessage(`{"endpoint":"https://other.example.com"}`)),
	})
	if err != nil || got.Name != "after" || !strings.Contains(string(got.Settings.JSON()), "other.example.com") {
		t.Fatalf("Update() = %+v, %v", got, err)
	}
	if _, err := s.Update(admin, v.ID, artifactstorage.UpdateInput{Settings: patch.Set(json.RawMessage(`{"endpoint":"x"}`))}); err == nil {
		t.Error("invalid settings are invalid input")
	}
	if _, err := s.Update(user, v.ID, artifactstorage.UpdateInput{Name: patch.Set("by-user")}); err == nil {
		t.Error("a user with no permission cannot update")
	}
}

func TestDefaultStorageIsOne(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	in := objectInput("first")
	in.IsDefault = true
	first, err := s.Create(admin, in)
	if err != nil || !first.IsDefault {
		t.Fatalf("Create(is_default) = %+v, %v", first, err)
	}
	second, err := s.Create(admin, objectInput("second"))
	if err != nil || second.IsDefault {
		t.Fatalf("Create() = %+v, %v, want not default", second, err)
	}
	if _, err := s.Update(admin, second.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(true)}); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "second" {
		t.Errorf("default storages = %v, want [second]", got)
	}
	third := objectInput("third")
	third.IsDefault = true
	if _, err := s.Create(admin, third); err != nil {
		t.Fatal(err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "third" {
		t.Errorf("default storages = %v, want [third]", got)
	}
	got, err := s.Update(admin, first.ID, artifactstorage.UpdateInput{IsDefault: patch.Set(false)})
	if err != nil || got.IsDefault {
		t.Fatalf("Update(is_default=false) = %+v, %v", got, err)
	}
	if got := e.defaults(t); len(got) != 1 || got[0] != "third" {
		t.Errorf("clearing a storage that is not the default changed the default: %v", got)
	}
	if _, err := s.Update(admin, first.ID, artifactstorage.UpdateInput{IsDefault: patch.Null[bool]()}); err == nil {
		t.Error("a null is_default is invalid input")
	}
}

// defaults returns the names of the storages marked as the default.
func (e env) defaults(t *testing.T) []string {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT name FROM artifact_storages WHERE is_default ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPurgeWithNamespacesIsAConflict(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	v, err := s.Create(admin, objectInput("with-namespace"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO storage_namespaces (artifact_storage_id, namespace) VALUES ($1, 'bucket')`, v.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err = s.Purge(admin, v.ID)
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Fatalf("Purge() error = %v, want a conflict", err)
	}
	if want := artifactstorage.HasNamespaces().Error(); err.Error() != want {
		t.Errorf("Purge() error = %q, want %q", err.Error(), want)
	}
	res, err := s.PartialBulkPurge(admin, []entity.ArtifactStorageID{v.ID})
	if err != nil || len(res.Failed) != 1 || len(res.Successes) != 0 {
		t.Errorf("PartialBulkPurge() = %+v, %v; the storage with namespaces fails", res, err)
	}
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM storage_namespaces WHERE artifact_storage_id = $1`, v.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Purge(admin, v.ID); err != nil {
		t.Errorf("a storage with no namespace is purged: %v", err)
	}
	if _, err := s.Get(admin, v.ID); err == nil {
		t.Error("a purged storage is not found")
	}
}

func TestSearchFilters(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	if _, err := s.Create(admin, objectInput("object")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(admin, vfsInput("vfs")); err != nil {
		t.Fatal(err)
	}
	byRegion, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{
		Settings: []entityext.KeyValue{{Key: "region", Value: entityext.StringValue("us-east-1")}},
	}})
	if err != nil || byRegion.Total != 1 || byRegion.Items[0].Name != "object" {
		t.Errorf("filter by region = %+v, %v", byRegion, err)
	}
	if _, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{
		Settings: []entityext.KeyValue{{Key: "base_path", Value: entityext.StringValue("/x")}},
	}}); err == nil {
		t.Error("a key no type declares is invalid input")
	}
	none := false
	empty, err := s.GlobalSearch(admin, artifactstorage.SearchInput{Filter: artifactstorage.Filter{
		Namespaces: &artifactstorage.NamespaceRelationFilter{Exists: &none},
	}})
	if err != nil || empty.Total != 2 {
		t.Errorf("filter by no namespace = %+v, %v", empty, err)
	}
}

func TestAggregateByType(t *testing.T) {
	e := newEnv(t)
	s, admin := e.store, e.admin
	for _, in := range []artifactstorage.CreateInput{objectInput("o1"), objectInput("o2"), vfsInput("v1")} {
		if _, err := s.Create(admin, in); err != nil {
			t.Fatal(err)
		}
	}
	agg, err := s.GlobalAggregate(admin, artifactstorage.AggregateInput{
		GroupBy: []query.Group[artifactstorage.GroupField]{{Field: artifactstorage.GroupType}},
	})
	if err != nil || agg.Total.Count != 3 || len(agg.Groups) != 2 {
		t.Fatalf("GlobalAggregate() = %+v, %v", agg, err)
	}
}

func TestTypes(t *testing.T) {
	e := newEnv(t)
	list, err := e.store.Types(e.admin)
	if err != nil || len(list) != 2 {
		t.Fatalf("Types() = %+v, %v", list, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := artifactstoragestore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
