package artifactregistrystore_test

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactregistrystore "github.com/lablup/backend.ai/internal/store/api/artifactregistry"
	"github.com/lablup/backend.ai/internal/store/api/audit"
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
	store       *artifactregistrystore.Store
	pool        *pgxpool.Pool
	admin, user context.Context
}

func newEnv(t *testing.T) env {
	t.Helper()
	return newEnvWith(t, rbacstore.NewReader())
}

// grants is a PermissionReader that gives each entity the bits in owned and no scope any.
type grants struct {
	owned map[entity.RuntimeID]rbac.Permission
}

func (g grants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = g.owned[id]
	}
	return out, nil
}

func (grants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes)), nil
}

func newEnvWith(t *testing.T, reader rbacstore.PermissionReader) env {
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
		Pipeline:   pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(reader, singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:      graph.New(),
		History:    history.New(),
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
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', 'm', $1, false, 'ready')`, v.ID.UUID()); err != nil {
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

// A caller with READ on the registry and on the credential imports a model: the scan carries
// the credential and the import, and the UPDATE of the registry a scan needs is not asked.
func TestImportModelNeedsReadOnTheRegistryAndTheCredentialNotUpdate(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	v, err := e.store.Create(e.admin, newInput("import-model"))
	if err != nil {
		t.Fatal(err)
	}
	cred := e.credential(t, "mine")
	rev := "main"
	in := artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "org/model", Revision: &rev, CredentialID: &cred}
	if _, err := e.store.ImportModel(e.user, in); err == nil {
		t.Fatal("an import with no READ on the registry is refused")
	} else if k, _ := errcode.KindOf(err); k != errcode.Forbidden {
		t.Fatalf("ImportModel() kind = %v, want Forbidden", k)
	}
	owned[v.ID.Runtime()] = rbac.PermissionRead
	if _, err := e.store.ImportModel(e.user, in); err == nil {
		t.Fatal("an import with no READ on the credential is refused")
	} else if k, _ := errcode.KindOf(err); k != errcode.Forbidden {
		t.Fatalf("ImportModel() kind = %v, want Forbidden", k)
	}
	owned[cred.Runtime()] = rbac.PermissionRead
	scan, err := e.store.ImportModel(e.user, in)
	if err != nil {
		t.Fatal(err)
	}
	if scan.State != artifactregistry.ScanPending || len(scan.Options.Models) != 1 || scan.Options.Models[0].ModelID != "org/model" || scan.ArtifactRevisionID != nil {
		t.Errorf("scan = %+v, want a pending scan of the model", scan)
	}
	var credential *uuid.UUID
	var requested bool
	if err := e.pool.QueryRow(t.Context(), `SELECT credential_id, import_requested FROM artifact_registry_scans WHERE id = $1`, scan.ID.UUID()).Scan(&credential, &requested); err != nil {
		t.Fatal(err)
	}
	if credential == nil || *credential != cred.UUID() || !requested {
		t.Errorf("scan row = %v, %v, want the credential and the import", credential, requested)
	}
	if _, err := e.store.RequestScan(e.user, artifactregistry.ScanInput{RegistryID: v.ID}); err == nil {
		t.Error("a caller with READ only cannot request a scan")
	}
}

// A second import while a scan has not finished is a conflict, and a vfolder the caller may
// not update is refused.
func TestImportModelConflictsAndNeedsUpdateOnTheVFolder(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	v, err := e.store.Create(e.admin, newInput("import-model-2"))
	if err != nil {
		t.Fatal(err)
	}
	owned[v.ID.Runtime()] = rbac.PermissionRead
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	in := artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "org/model", TargetVFolderID: &folder}
	if _, err := e.store.ImportModel(e.user, in); err == nil {
		t.Fatal("an import into a vfolder with no UPDATE on it is refused")
	} else if k, _ := errcode.KindOf(err); k != errcode.Forbidden {
		t.Fatalf("ImportModel() kind = %v, want Forbidden", k)
	}
	in.TargetVFolderID = nil
	if _, err := e.store.ImportModel(e.user, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.ImportModel(e.user, in); err == nil {
		t.Fatal("a second import is refused while the scan has not finished")
	} else if k, _ := errcode.KindOf(err); k != errcode.Conflict {
		t.Fatalf("second ImportModel() kind = %v, want Conflict", k)
	}
}

// A credential whose type the registry type does not take is invalid input.
func TestImportModelRefusesACredentialTheRegistryTypeDoesNotTake(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("import-model-3"))
	if err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO credentials (name, type, secret) VALUES ('keys', 'aws_key', 'x') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	cred := entity.NewID[entity.CredentialKind](id)
	_, err = e.store.ImportModel(e.admin, artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "org/model", CredentialID: &cred})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("ImportModel() kind = %v, %v, want InvalidInput", k, err)
	}
}

// A credential whose purge is requested is refused.
func TestImportModelRefusesAPurgingCredential(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("import-model-4"))
	if err != nil {
		t.Fatal(err)
	}
	cred := e.credential(t, "going")
	if _, err := e.pool.Exec(t.Context(), `UPDATE credentials SET state = 'purging', desired_state = 'purged' WHERE id = $1`, cred.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err = e.store.ImportModel(e.admin, artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "org/model", CredentialID: &cred})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Fatalf("ImportModel() with a purging credential kind = %v, %v, want Conflict", k, err)
	}
}

// A scan of the whole registry that has not finished does not block an import, and an import of
// the model that has not finished blocks another import of it (the case of the id does not matter)
// with a code of its own, while an import of another model goes through.
func TestImportModelIsNotBlockedByAnAdminScanAndOnlyConflictsWithTheSameModel(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, newInput("import-model-5"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.RequestScan(e.admin, artifactregistry.ScanInput{RegistryID: v.ID}); err != nil {
		t.Fatal(err)
	}
	first, err := e.store.ImportModel(e.admin, artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "org/model"})
	if err != nil || first.State != artifactregistry.ScanPending {
		t.Fatalf("ImportModel() during an admin scan = %+v, %v, want a pending scan", first, err)
	}
	_, err = e.store.ImportModel(e.admin, artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "ORG/Model"})
	var coded *errcode.Error
	if !errors.As(err, &coded) || coded.Code() != "artifact-registry-scan_create_conflict" {
		t.Fatalf("second ImportModel() of the same model = %v, want artifact-registry-scan_create_conflict", err)
	}
	if _, err := e.store.ImportModel(e.admin, artifactregistry.ImportModelInput{RegistryID: v.ID, ModelID: "org/other"}); err != nil {
		t.Fatalf("ImportModel() of another model = %v, want it to go through", err)
	}
	if _, err := e.store.RequestScan(e.admin, artifactregistry.ScanInput{RegistryID: v.ID}); err == nil {
		t.Error("a second scan of the whole registry is a conflict")
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := artifactregistrystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func (e env) credential(t *testing.T, name string) entity.CredentialID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `INSERT INTO credentials (name, type, secret) VALUES ($1, 'token', 'x') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.CredentialKind](id)
}

// An update that sets a credential needs READ on the credential as well as UPDATE on the
// registry.
func TestUpdateWithACredentialNeedsReadOnTheCredential(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	v, err := e.store.Create(e.admin, newInput("withcred"))
	if err != nil {
		t.Fatal(err)
	}
	cred := e.credential(t, "cred")
	owned[v.ID.Runtime()] = rbac.PermissionUpdate
	in := artifactregistry.UpdateInput{CredentialID: patch.Set(cred)}
	if _, err := e.store.Update(e.user, v.ID, in); err == nil {
		t.Fatal("an update of the credential with no READ on it is refused")
	} else if k, _ := errcode.KindOf(err); k != errcode.Forbidden {
		t.Fatalf("Update() kind = %v, want Forbidden", k)
	}
	owned[cred.Runtime()] = rbac.PermissionRead
	got, err := e.store.Update(e.user, v.ID, in)
	if err != nil || got.CredentialID == nil || *got.CredentialID != cred {
		t.Fatalf("Update() = %+v, %v, want the credential set", got, err)
	}
}

// A bulk update runs the items with a credential as updates of their own and answers in the
// order of the items.
func TestPartialBulkUpdateKeepsTheOrderOfItemsAndRefusesTheCredentialItem(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	var ids []entity.ArtifactRegistryID
	for _, name := range []string{"a", "b", "c"} {
		v, err := e.store.Create(e.admin, newInput(name))
		if err != nil {
			t.Fatal(err)
		}
		owned[v.ID.Runtime()] = rbac.PermissionUpdate
		ids = append(ids, v.ID)
	}
	cred := e.credential(t, "bulk")
	items := []artifactregistry.UpdateItem{
		{ID: ids[0], Input: artifactregistry.UpdateInput{URL: patch.Set("https://a2")}},
		{ID: ids[1], Input: artifactregistry.UpdateInput{CredentialID: patch.Set(cred)}},
		{ID: ids[2], Input: artifactregistry.UpdateInput{URL: patch.Set("https://c2")}},
	}
	res, err := e.store.PartialBulkUpdate(e.user, items)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || res.Successes[0].ID != ids[0] || res.Successes[1].ID != ids[2] || len(res.Failed) != 1 || res.Failed[0].ID != ids[1] {
		t.Fatalf("PartialBulkUpdate() = %+v, want a and c done in order and b refused", res)
	}
	owned[cred.Runtime()] = rbac.PermissionRead
	res, err = e.store.PartialBulkUpdate(e.user, items)
	if err != nil || len(res.Successes) != 3 || res.Successes[1].ID != ids[1] || len(res.Failed) != 0 {
		t.Fatalf("PartialBulkUpdate() = %+v, %v, want all three in the order of the items", res, err)
	}
}

// SearchReadable returns the registries the caller holds READ on, an empty page (not a refusal)
// to a caller that holds none, and every registry to a superadmin and a monitor. The type filter
// and the page apply to the readable registries only.
func TestSearchReadableKeepsTheRegistriesTheCallerMayRead(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	var ids []entity.ArtifactRegistryID
	for _, name := range []string{"readable-a", "readable-b", "readable-c"} {
		v, err := e.store.Create(e.admin, newInput(name))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	names := func(res query.Result[artifactregistry.Registry]) []string {
		out := make([]string, len(res.Items))
		for i, v := range res.Items {
			out[i] = v.Name
		}
		slices.Sort(out)
		return out
	}
	search := func(ctx context.Context, in artifactregistry.SearchInput) query.Result[artifactregistry.Registry] {
		res, err := e.store.SearchReadable(ctx, in)
		if err != nil {
			t.Fatalf("SearchReadable() = %v", err)
		}
		return res
	}

	if res := search(e.user, artifactregistry.SearchInput{}); len(res.Items) != 0 || res.Total != 0 {
		t.Errorf("a caller with no READ got %v (total %d), want an empty page", names(res), res.Total)
	}
	owned[ids[0].Runtime()] = rbac.PermissionRead
	owned[ids[2].Runtime()] = rbac.PermissionRead
	owned[ids[1].Runtime()] = rbac.PermissionUpdate
	res := search(e.user, artifactregistry.SearchInput{})
	if got := names(res); !slices.Equal(got, []string{"readable-a", "readable-c"}) || res.Total != 2 {
		t.Errorf("a caller with READ on two got %v (total %d), want readable-a, readable-c", got, res.Total)
	}
	hf := artifactregistry.Huggingface
	if got := names(search(e.user, artifactregistry.SearchInput{Filter: artifactregistry.Filter{Type: &query.StringFilter{Equals: &hf}}})); len(got) != 2 {
		t.Errorf("the type filter huggingface got %v, want the two readable ones", got)
	}
	other := artifactregistry.Reservoir
	if got := names(search(e.user, artifactregistry.SearchInput{Filter: artifactregistry.Filter{Type: &query.StringFilter{Equals: &other}}})); len(got) != 0 {
		t.Errorf("the type filter reservoir got %v, want none", got)
	}
	tooMany := 101
	if _, err := e.store.SearchReadable(userCtx(rbac.User), artifactregistry.SearchInput{Page: query.Page{Limit: &tooMany}}); err == nil {
		t.Error("a page over the maximum is invalid input, also for a caller that may read none")
	} else if k, _ := errcode.KindOf(err); k != errcode.InvalidInput {
		t.Errorf("a page over the maximum: kind = %v, want InvalidInput", k)
	}
	one := 1
	page := search(e.user, artifactregistry.SearchInput{Page: query.Page{Limit: &one}})
	if len(page.Items) != 1 || page.Total != 2 {
		t.Errorf("a page of one got %d items (total %d), want 1 of 2", len(page.Items), page.Total)
	}
	byName := []query.Order[artifactregistry.OrderField]{{Field: artifactregistry.OrderName, Direction: query.Asc}}
	offset := 1
	next := search(e.user, artifactregistry.SearchInput{Order: byName, Page: query.Page{Limit: &one, Offset: &offset}})
	if got := names(next); !slices.Equal(got, []string{"readable-c"}) || next.Total != 2 {
		t.Errorf("by name, limit 1, offset 1 got %v (total %d), want readable-c of 2", got, next.Total)
	}
	for _, role := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor} {
		if got := names(search(userCtx(role), artifactregistry.SearchInput{})); len(got) != 3 {
			t.Errorf("role %v got %v, want every registry", role, got)
		}
	}
}
