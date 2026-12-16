package artifactrevisionstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactrevisionstore "github.com/lablup/backend.ai/internal/store/api/artifactrevision"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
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
	store       *artifactrevisionstore.Store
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
	store, err := artifactrevisionstore.New(artifactrevisionstore.Deps{
		Pools:           db.NewPools(pool, nil, nil, ""),
		Gate:            rbacstore.NewGate(rbacstore.NewReader(), singletons),
		Audit:           dropAudit{},
		History:         history.New(),
		Positions:       writepos.New(),
		Wakeup:          dropWake{},
		ArtifactStorage: "storage",
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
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
	q(`INSERT INTO artifacts (type, name, registry_id) VALUES ('model', $1, $2) RETURNING id`, &artifact, name, registry)
	q(`INSERT INTO artifact_revisions (artifact_id, version, state) VALUES ($1, 'v1', $2) RETURNING id`, &id, artifact, state)
	return entity.NewFieldID[entity.ArtifactRevisionKind](id)
}

func (e env) addStorage(t *testing.T) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), `WITH s AS (
		INSERT INTO artifact_storages (name, type, storage_proxy_name) VALUES ('storage', 'vfs_storage', 'proxy') RETURNING id)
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
