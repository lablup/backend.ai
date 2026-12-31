package modelcardstore_test

import (
	"context"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	modelcardstore "github.com/lablup/backend.ai/internal/store/api/modelcard"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

// grants gives the bits it names on the entities and, as governed, on the scopes.
type grants struct {
	owned    map[entity.RuntimeID]rbac.Permission
	governed map[entity.RuntimeID]rbac.Permission
}

func (g grants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = g.owned[id]
	}
	return out, nil
}

func (g grants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, sc := range q.Scopes {
		out[sc] = g.governed[sc]
	}
	return out, nil
}

type env struct {
	pool  *pgxpool.Pool
	store *modelcardstore.Store
}

func ctxOf(id entity.UserID, role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	u := requestctx.ActorUser{ID: id, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newUserID() entity.UserID { return entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())) }

// newEnv builds the store on a test database; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	return (&env{pool: pool}).withReader(t, nil)
}

// withReader builds a store on the pool of e that decides by the permission reader g, or the
// real one when g is nil. The rows of e are the rows of the new env.
func (e *env) withReader(t *testing.T, g rbacstore.PermissionReader) *env {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.pool)
	if err != nil {
		t.Fatal(err)
	}
	if g == nil {
		g = rbacstore.NewReader()
	}
	store, err := modelcardstore.New(modelcardstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(g, singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: e.pool, store: store}
}

// store is a model-store project with its virtual folders, and a creator user.
type storeRows struct {
	domain  entity.DomainID
	project entity.ProjectID
	folder  entity.VFolderID
	creator entity.UserID
}

// seed inserts a domain, a model-store project with a model folder and a general folder, and a
// user, and gives the project and the user a node in the permission graph.
func (e *env) seed(t *testing.T, name string) storeRows {
	t.Helper()
	ctx := t.Context()
	var domain, project, folder, user uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "d-"+name).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('p', 0, 0, 0) ON CONFLICT DO NOTHING`,
		`INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count) VALUES ('p', 0, 0, 0, 0) ON CONFLICT DO NOTHING`,
	} {
		if _, err := e.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO projects (name, domain_id, type, resource_policy, total_resource_slots, allowed_vfolder_hosts)
		VALUES ($1, $2, 'model-store', 'p', '{}', '{}') RETURNING id`, "p-"+name, domain).Scan(&project); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO vfolders (name, project_id, unmanaged_path, quota_scope_id, usage_mode, cloneable, default_mount_permission, state)
		VALUES ('model', $1, '/mnt/model', 'user:x', 'model', false, 'rw', 'ready') RETURNING id`, project).Scan(&folder); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p', false, rp.id, sp.id FROM rp, sp RETURNING id`, "u-"+name, domain).Scan(&user); err != nil {
		t.Fatal(err)
	}
	rows := storeRows{
		domain: entity.NewID[entity.DomainKind](domain), project: entity.NewID[entity.ProjectKind](project),
		folder: entity.NewID[entity.VFolderKind](folder), creator: entity.NewID[entity.UserKind](user),
	}
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, id := range []entity.RuntimeID{rows.project.Runtime(), rows.creator.Runtime()} {
		if err := graph.New().ProvisionGlobal(ctx, tx, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return rows
}
