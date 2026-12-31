package artifactrevisionstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactrevisionstore "github.com/lablup/backend.ai/internal/store/api/artifactrevision"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// dropAudit keeps the entries it is given.
type dropAudit struct{ entries *[]audit.Entry }

func (a dropAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	if a.entries != nil {
		*a.entries = append(*a.entries, e)
	}
	return nil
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
	entries     *[]audit.Entry
	store       *artifactrevisionstore.Store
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
	entries := new([]audit.Entry)
	exts, err := artifactregistry.NewExtensions()
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifactrevisionstore.New(artifactrevisionstore.Deps{
		Pipeline:   pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(reader, singletons), Audit: dropAudit{entries: entries}, Positions: writepos.New()},
		History:    history.New(),
		Wakeup:     dropWake{},
		Extensions: exts,
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{entries: entries, store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// seed inserts a registry, an artifact and a revision in the state and returns the revision id.
func (e env) seed(t *testing.T, name, state string) entity.ArtifactRevisionID {
	t.Helper()
	var registry, artifact, id uuid.UUID
	q := func(sql string, dest *uuid.UUID, args ...any) {
		t.Helper()
		if err := e.pool.QueryRow(t.Context(), sql, args...).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	q(`INSERT INTO artifact_registries (name, type, url) VALUES ($1, 'huggingface', 'https://hf.co') RETURNING id`, &registry, name)
	q(`INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', $1, $2, false, 'ready') RETURNING id`, &artifact, name, registry)
	q(`INSERT INTO artifact_revisions (artifact_id, version, state) VALUES ($1, 'v1', $2) RETURNING id`, &id, artifact, state)
	return entity.NewFieldID[entity.ArtifactRevisionKind](id)
}

func (e env) addStorage(t *testing.T) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `WITH s AS (
		INSERT INTO artifact_storages (name, type, storage_proxy_name, is_default) VALUES ('storage', 'vfs_storage', 'proxy', true) RETURNING id)
		INSERT INTO storage_namespaces (artifact_storage_id, namespace) SELECT id, 'ns' FROM s`); err != nil {
		t.Fatal(err)
	}
}

func TestImportWithNoStorageIsInvalid(t *testing.T) {
	e := newEnv(t)
	id := e.seed(t, "nostorage", "scanned")
	_, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("Import() kind = %v, %v, want InvalidInput", k, err)
	}
}

// addStorageNamed inserts a storage with one namespace, marked as the default or not, and
// returns the id of the namespace.
func (e env) addStorageNamed(t *testing.T, name string, isDefault bool) uuid.UUID {
	t.Helper()
	var ns uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `WITH s AS (
		INSERT INTO artifact_storages (name, type, storage_proxy_name, is_default) VALUES ($1, 'vfs_storage', 'proxy', $2) RETURNING id)
		INSERT INTO storage_namespaces (artifact_storage_id, namespace) SELECT id, 'ns' FROM s RETURNING id`, name, isDefault).Scan(&ns); err != nil {
		t.Fatal(err)
	}
	return ns
}

func TestImportGoesToTheDefaultStorage(t *testing.T) {
	e := newEnv(t)
	e.addStorageNamed(t, "plain", false)
	want := e.addStorageNamed(t, "default", true)
	id := e.seed(t, "default", "scanned")
	got, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got.StorageNamespaceID == nil || got.StorageNamespaceID.UUID() != want {
		t.Errorf("Import() namespace = %v, want %v", got.StorageNamespaceID, want)
	}
}

func TestImportWithNoDefaultStorageIsInvalid(t *testing.T) {
	e := newEnv(t)
	e.addStorageNamed(t, "plain", false)
	id := e.seed(t, "nodefault", "scanned")
	_, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("Import() kind = %v, %v, want InvalidInput", k, err)
	}
}

func TestImportWithADefaultStorageWithoutNamespaceIsInvalid(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO artifact_storages (name, type, storage_proxy_name, is_default) VALUES ('empty', 'vfs_storage', 'proxy', true)`); err != nil {
		t.Fatal(err)
	}
	id := e.seed(t, "nonamespace", "scanned")
	_, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Errorf("Import() kind = %v, %v, want InvalidInput", k, err)
	}
}

func TestImportAndCancel(t *testing.T) {
	e := newEnv(t)
	e.addStorage(t)
	id := e.seed(t, "import", "scanned")
	got, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got.DesiredState != artifactrevision.DesiredAvailable || got.State != artifactrevision.StateScanned || got.ImportID == nil || got.StorageNamespaceID == nil {
		t.Errorf("Import() = %+v", got)
	}
	_, err = e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("second Import() kind = %v, %v, want Conflict", k, err)
	}
	got, err = e.store.Cancel(e.admin, id)
	if err != nil || got.DesiredState != artifactrevision.NoRequest {
		t.Errorf("Cancel() = %+v, %v", got, err)
	}
	if _, err := e.store.Cancel(e.admin, id); err == nil {
		t.Error("a cancel with no request is a conflict")
	}
	if _, err := e.store.Import(e.user, id, artifactrevision.ImportInput{}); err == nil {
		t.Error("a user with no permission cannot import")
	}
}

func TestImportOfAvailableIsKeptUnlessForced(t *testing.T) {
	e := newEnv(t)
	e.addStorage(t)
	id := e.seed(t, "keep", "available")
	got, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{})
	if err != nil || got.DesiredState != artifactrevision.NoRequest || got.State != artifactrevision.StateAvailable {
		t.Fatalf("Import() = %+v, %v", got, err)
	}
	got, err = e.store.Import(e.admin, id, artifactrevision.ImportInput{Force: true})
	if err != nil || got.DesiredState != artifactrevision.DesiredAvailable || got.State != artifactrevision.StateScanned {
		t.Errorf("forced Import() = %+v, %v", got, err)
	}
}

func TestCleanupAndApproval(t *testing.T) {
	e := newEnv(t)
	id := e.seed(t, "cleanup", "available")
	got, err := e.store.Cleanup(e.admin, id)
	if err != nil || got.DesiredState != artifactrevision.DesiredScanned {
		t.Fatalf("Cleanup() = %+v, %v", got, err)
	}
	if _, err := e.store.Cleanup(e.admin, id); err == nil {
		t.Error("a cleanup with a request is a conflict")
	}
	waiting := e.seed(t, "waiting", "needs_approval")
	got, err = e.store.Approve(e.admin, waiting)
	if err != nil || got.State != artifactrevision.StateAvailable {
		t.Errorf("Approve() = %+v, %v", got, err)
	}
	if _, err := e.store.Reject(e.admin, waiting); err == nil {
		t.Error("a reject of a revision that does not wait is a conflict")
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := artifactrevisionstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// artifactOf is the runtime id of the artifact that owns the revision.
func (e env) artifactOf(t *testing.T, id entity.ArtifactRevisionID) entity.RuntimeID {
	t.Helper()
	var artifact uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT artifact_id FROM artifact_revisions WHERE id = $1`, id.UUID()).Scan(&artifact); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ArtifactKind](artifact).Runtime()
}

// An import into a vfolder needs UPDATE on the vfolder as well as on the artifact.
func TestImportIntoAVFolderNeedsUpdateOnTheVFolder(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	e.addStorage(t)
	id := e.seed(t, "vfolder", "scanned")
	owned[e.artifactOf(t, id)] = rbac.PermissionUpdate
	vfolder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	_, err := e.store.Import(e.user, id, artifactrevision.ImportInput{TargetVFolderID: &vfolder})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Forbidden {
		t.Fatalf("Import() kind = %v, %v, want Forbidden", k, err)
	}
	if _, err := e.store.Import(e.user, id, artifactrevision.ImportInput{}); err != nil {
		t.Fatalf("an import with no vfolder needs no more: %v", err)
	}
}

// A bulk import runs the items with a vfolder as imports of their own and answers in the order
// of the items.
func TestPartialBulkImportKeepsTheOrderOfItemsAndRefusesTheVFolderItem(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	e.addStorage(t)
	var ids []entity.ArtifactRevisionID
	for _, name := range []string{"a", "b", "c"} {
		id := e.seed(t, name, "scanned")
		owned[e.artifactOf(t, id)] = rbac.PermissionUpdate
		ids = append(ids, id)
	}
	vfolder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	res, err := e.store.PartialBulkImport(e.user, []artifactrevision.ImportItem{
		{ID: ids[0]}, {ID: ids[1], Input: artifactrevision.ImportInput{TargetVFolderID: &vfolder}}, {ID: ids[2]},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 2 || res.Successes[0].ID != ids[0] || res.Successes[1].ID != ids[2] || len(res.Failed) != 1 || res.Failed[0].ID != ids[1] {
		t.Fatalf("PartialBulkImport() = %+v, want a and c done in order and b refused", res)
	}
}

// addCredential inserts a ready credential of the type and returns its id.
func (e env) addCredential(t *testing.T, typ string) entity.CredentialID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO credentials (name, type, secret) VALUES ($1, $2, 'x') RETURNING id`, "cred-"+typ, typ).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.CredentialKind](id)
}

// importCredential is the credential the revision's import names, nil for none.
func (e env) importCredential(t *testing.T, id entity.ArtifactRevisionID) *uuid.UUID {
	t.Helper()
	var got *uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT import_credential_id FROM artifact_revisions WHERE id = $1`, id.UUID()).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// An import with a credential records it, and one without leaves the registry credential.
func TestImportRecordsTheCredential(t *testing.T) {
	e := newEnv(t)
	e.addStorage(t)
	id := e.seed(t, "cred", "scanned")
	cred := e.addCredential(t, "token")
	if _, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{CredentialID: &cred}); err != nil {
		t.Fatal(err)
	}
	if got := e.importCredential(t, id); got == nil || *got != cred.UUID() {
		t.Fatalf("import_credential_id = %v, want %v", got, cred.UUID())
	}
	if _, err := e.store.Cancel(e.admin, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{}); err != nil {
		t.Fatal(err)
	}
	if got := e.importCredential(t, id); got != nil {
		t.Fatalf("import_credential_id = %v, want none: the registry credential", got)
	}
}

// A credential of a type the registry does not take is invalid and the request is not made.
func TestImportRefusesACredentialTypeTheRegistryDoesNotTake(t *testing.T) {
	e := newEnv(t)
	e.addStorage(t)
	id := e.seed(t, "badtype", "scanned")
	cred := e.addCredential(t, "basic")
	_, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{CredentialID: &cred})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.InvalidInput {
		t.Fatalf("Import() kind = %v, %v, want InvalidInput", k, err)
	}
	var desired *string
	if err := e.pool.QueryRow(t.Context(), `SELECT desired_state FROM artifact_revisions WHERE id = $1`, id.UUID()).Scan(&desired); err != nil {
		t.Fatal(err)
	}
	if desired != nil || e.importCredential(t, id) != nil {
		t.Fatalf("the request was made: desired_state = %v", desired)
	}
}

// Cancelling a request still in scanned lets go of the credential, so its purge goes on.
func TestCancelOfAScannedImportLetsGoOfTheCredential(t *testing.T) {
	e := newEnv(t)
	e.addStorage(t)
	id := e.seed(t, "cancel", "scanned")
	cred := e.addCredential(t, "token")
	if _, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{CredentialID: &cred}); err != nil {
		t.Fatal(err)
	}
	if e.importCredential(t, id) == nil {
		t.Fatal("the import did not record the credential")
	}
	if _, err := e.store.Cancel(e.admin, id); err != nil {
		t.Fatal(err)
	}
	if got := e.importCredential(t, id); got != nil {
		t.Fatalf("import_credential_id = %v after the cancel, want none", got)
	}
	if _, err := e.pool.Exec(t.Context(), `DELETE FROM credentials WHERE id = $1`, cred.UUID()); err != nil {
		t.Fatalf("the credential is still held: %v", err)
	}
}

// A credential whose purge is requested is a conflict, and the request is not made.
func TestImportRefusesACredentialUnderPurge(t *testing.T) {
	e := newEnv(t)
	e.addStorage(t)
	id := e.seed(t, "purging", "scanned")
	cred := e.addCredential(t, "token")
	if _, err := e.pool.Exec(t.Context(), `UPDATE credentials SET desired_state = 'purged' WHERE id = $1`, cred.UUID()); err != nil {
		t.Fatal(err)
	}
	_, err := e.store.Import(e.admin, id, artifactrevision.ImportInput{CredentialID: &cred})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Fatalf("Import() kind = %v, %v, want Conflict", k, err)
	}
	if e.importCredential(t, id) != nil {
		t.Fatal("the request was made")
	}
}

// An import with a credential the user cannot READ is refused, and the request is not made.
func TestImportWithAnUnreadableCredentialIsForbidden(t *testing.T) {
	owned := map[entity.RuntimeID]rbac.Permission{}
	e := newEnvWith(t, grants{owned: owned})
	e.addStorage(t)
	id := e.seed(t, "unreadable", "scanned")
	owned[e.artifactOf(t, id)] = rbac.PermissionUpdate
	cred := e.addCredential(t, "token")
	_, err := e.store.Import(e.user, id, artifactrevision.ImportInput{CredentialID: &cred})
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Forbidden {
		t.Fatalf("Import() kind = %v, %v, want Forbidden", k, err)
	}
	var desired *string
	if err := e.pool.QueryRow(t.Context(), `SELECT desired_state FROM artifact_revisions WHERE id = $1`, id.UUID()).Scan(&desired); err != nil {
		t.Fatal(err)
	}
	if desired != nil || e.importCredential(t, id) != nil {
		t.Fatalf("the request was made: desired_state = %v", desired)
	}
	refused := false
	for _, en := range *e.entries {
		refused = refused || en.Result == audit.Refused
	}
	if !refused {
		t.Fatalf("no refused audit entry of the import: %+v", *e.entries)
	}
	owned[cred.Runtime()] = rbac.PermissionRead
	if _, err := e.store.Import(e.user, id, artifactrevision.ImportInput{CredentialID: &cred}); err != nil {
		t.Fatalf("a readable credential is taken: %v", err)
	}
}

// setWithoutForeignKeys runs one update with the foreign keys off, for a column that names a row
// the test does not create.
func (e env) setWithoutForeignKeys(t *testing.T, sql string, args ...any) {
	t.Helper()
	ctx := t.Context()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSearchNegationsKeepTheRevisionsWithoutAValue(t *testing.T) {
	e := newEnv(t)
	set, none := e.seed(t, "set", "scanned"), e.seed(t, "none", "scanned")
	namespace, folder := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.setWithoutForeignKeys(t, `UPDATE artifact_revisions SET desired_state = 'scanned', remote_state = 'scanned', size_bytes = 10,
		storage_namespace_id = $2, target_vfolder_id = $3 WHERE id = $1`, set.UUID(), namespace, folder)
	search := func(f artifactrevision.Filter) []entity.ArtifactRevisionID {
		t.Helper()
		res, err := e.store.GlobalSearch(e.admin, artifactrevision.SearchInput{Filter: f, Page: query.Page{Limit: new(10)}})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]entity.ArtifactRevisionID, len(res.Items))
		for i, v := range res.Items {
			out[i] = v.ID
		}
		return out
	}
	ten := int64(10)
	desired, remote := artifactrevision.DesiredScanned, artifactrevision.RemoteScanned
	for name, c := range map[string]struct {
		positive, negative artifactrevision.Filter
	}{
		"desired state": {
			artifactrevision.Filter{DesiredState: &query.EnumFilter[artifactrevision.DesiredState]{Equals: &desired}},
			artifactrevision.Filter{DesiredState: &query.EnumFilter[artifactrevision.DesiredState]{NotEquals: &desired}},
		},
		"remote state": {
			artifactrevision.Filter{RemoteState: &query.EnumFilter[artifactrevision.RemoteState]{In: []artifactrevision.RemoteState{remote}}},
			artifactrevision.Filter{RemoteState: &query.EnumFilter[artifactrevision.RemoteState]{NotIn: []artifactrevision.RemoteState{remote}}},
		},
		"size": {
			artifactrevision.Filter{SizeBytes: &query.IntFilter{Equals: &ten}},
			artifactrevision.Filter{SizeBytes: &query.IntFilter{NotEquals: &ten}},
		},
		"storage namespace": {
			artifactrevision.Filter{StorageNamespaceID: &query.UUIDFilter{Equals: &namespace}},
			artifactrevision.Filter{StorageNamespaceID: &query.UUIDFilter{NotEquals: &namespace}},
		},
		"target vfolder": {
			artifactrevision.Filter{TargetVFolderID: &query.UUIDFilter{In: []uuid.UUID{folder}}},
			artifactrevision.Filter{TargetVFolderID: &query.UUIDFilter{NotIn: []uuid.UUID{folder}}},
		},
	} {
		if got := search(c.positive); len(got) != 1 || got[0] != set {
			t.Errorf("%s: positive = %v, want the revision with a value", name, got)
		}
		if got := search(c.negative); len(got) != 1 || got[0] != none {
			t.Errorf("%s: negative = %v, want the revision without a value", name, got)
		}
	}
}
