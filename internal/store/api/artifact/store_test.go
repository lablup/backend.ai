package artifactstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	artifactstore "github.com/lablup/backend.ai/internal/store/api/artifact"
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
	store       *artifactstore.Store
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
	store, err := artifactstore.New(artifactstore.Deps{
		Extensions: exts,
		Pipeline:   pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:      graph.New(),
		History:    history.New(),
		Wakeup:     dropWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{store: store, pool: pool, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// seed inserts a registry and an artifact under it and returns the artifact id.
func (e env) seed(t *testing.T, name string) entity.ArtifactID {
	t.Helper()
	var registry, id uuid.UUID
	err := e.pool.QueryRow(t.Context(),
		`INSERT INTO artifact_registries (name, type, url) VALUES ($1, 'huggingface', 'https://hf.co') RETURNING id`, name).Scan(&registry)
	if err != nil {
		t.Fatal(err)
	}
	err = e.pool.QueryRow(t.Context(),
		`INSERT INTO artifacts (type, name, registry_id, readonly, state) VALUES ('model', $1, $2, false, 'ready') RETURNING id`, name, registry).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.ArtifactKind](id)
}

func (e env) addRevision(t *testing.T, id entity.ArtifactID, state string) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO artifact_revisions (artifact_id, version, state) VALUES ($1, 'v1', $2)`, id.UUID(), state); err != nil {
		t.Fatal(err)
	}
}

func TestSoftDeleteAndRestore(t *testing.T) {
	e := newEnv(t)
	id := e.seed(t, "sd")
	got, err := e.store.SoftDelete(e.admin, id)
	if err != nil || got.State != lifecycle.StateDeleted || got.DeletedAt == nil {
		t.Fatalf("SoftDelete() = %+v, %v", got, err)
	}
	got, err = e.store.Restore(e.admin, id)
	if err != nil || got.State != lifecycle.StateReady || got.DeletedAt != nil {
		t.Fatalf("Restore() = %+v, %v", got, err)
	}
	if _, err := e.store.SoftDelete(e.user, id); err == nil {
		t.Error("a user with no permission cannot soft delete")
	}
}

func TestSearchHidesDeletedByDefault(t *testing.T) {
	e := newEnv(t)
	id := e.seed(t, "hidden")
	if _, err := e.store.SoftDelete(e.admin, id); err != nil {
		t.Fatal(err)
	}
	res, err := e.store.GlobalSearch(e.admin, artifact.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Items {
		if it.ID == id {
			t.Error("a search with no state condition returns a deleted artifact")
		}
	}
}

func TestPurge(t *testing.T) {
	e := newEnv(t)
	id := e.seed(t, "purge")
	_, err := e.store.Purge(e.admin, id)
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("Purge() of a ready artifact kind = %v, %v, want Conflict", k, err)
	}
	if _, err := e.store.SoftDelete(e.admin, id); err != nil {
		t.Fatal(err)
	}
	e.addRevision(t, id, "available")
	_, err = e.store.Purge(e.admin, id)
	if k, ok := errcode.KindOf(err); !ok || k != errcode.Conflict {
		t.Errorf("Purge() with stored files kind = %v, %v, want Conflict", k, err)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE artifact_revisions SET state = 'scanned' WHERE artifact_id = $1`, id.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Purge(e.admin, id); err != nil {
		t.Errorf("Purge() of a deleted artifact with scanned revisions: %v", err)
	}
	if _, err := e.store.Get(e.admin, id); err == nil {
		t.Error("the artifact is gone after purge")
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := artifactstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
