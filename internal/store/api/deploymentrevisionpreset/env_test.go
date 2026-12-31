package deploymentrevisionpresetstore_test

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
	deploymentrevisionpresetstore "github.com/lablup/backend.ai/internal/store/api/deploymentrevisionpreset"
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
	pool   *pgxpool.Pool
	store  *deploymentrevisionpresetstore.Store
	public entity.RuntimeID
	admin  context.Context
	user   context.Context
	// reader holds a role with READ on the presets in the public scope.
	reader context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx, _ := userCtxWithID(role)
	return ctx
}

func userCtxWithID(role rbac.SystemRole) (context.Context, entity.UserID) {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u)), user
}

// newEnv builds the store on a test database; the test is skipped under -short.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := (&env{pool: dbtest.New(t)}).withReader(t, nil)
	reader, readerID := userCtxWithID(rbac.User)
	grantPublicRead(t, e.pool, e.public, readerID)
	e.reader = reader
	return e
}

// grantPublicRead gives the user a role of the public scope with READ on the presets, as the
// public member role does. The users table is outside the graph, so the foreign key of the
// relation is dropped.
func grantPublicRead(t *testing.T, pool *pgxpool.Pool, public entity.RuntimeID, user entity.UserID) {
	t.Helper()
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `ALTER TABLE role_user_relations DROP CONSTRAINT IF EXISTS fk_role_user_relations_user_id_users`); err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id)
		VALUES ('public-reader', 'custom', 'ready', $1, $2) RETURNING id`, string(public.Type), public.UUID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, $2, $3, true)`,
		role, string(entity.DeploymentPresetKind{}.Type()), int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2)`, user.UUID(), role); err != nil {
		t.Fatal(err)
	}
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
	store, err := deploymentrevisionpresetstore.New(deploymentrevisionpresetstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.pool, nil, nil, ""), Gate: rbacstore.NewGate(g, singletons), Audit: dropAudit{}, Positions: writepos.New()},
		Graph:    graph.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: e.pool, store: store, public: singletons.Public, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User), reader: e.reader}
}

// fixture is the rows a preset names: a runtime variant with a preset of each value type, an
// image and the slot types cpu and mem.
type fixture struct {
	variant entity.RuntimeVariantID
	image   entity.ImageID
	str     entity.RuntimeVariantPresetID
	number  entity.RuntimeVariantPresetID
}

func (e *env) seed(t *testing.T, name string) fixture {
	t.Helper()
	ctx := t.Context()
	var f fixture
	var variant, str, number uuid.UUID
	if err := e.pool.QueryRow(ctx, `INSERT INTO runtime_variants (name, default_model_definition) VALUES ($1, '{}') RETURNING id`, name).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO runtime_variant_presets (runtime_variant_id, name, rank, preset_target, value_type, key) VALUES ($1, $2, 1, 'env', $3, $2) RETURNING id`
	if err := e.pool.QueryRow(ctx, insert, variant, "text", "str").Scan(&str); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, insert, variant, "count", "int").Scan(&number); err != nil {
		t.Fatal(err)
	}
	for _, slot := range []string{"cpu", "mem"} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') ON CONFLICT DO NOTHING`, slot); err != nil {
			t.Fatal(err)
		}
	}
	var image uuid.UUID
	if err := e.pool.QueryRow(ctx, `WITH s AS (INSERT INTO container_registries (registry_name, url, type) VALUES ($1, $2, 'docker') RETURNING id),
		n AS (INSERT INTO container_registry_namespaces (registry_id, namespace) SELECT id, 'lib' FROM s RETURNING id)
		INSERT INTO images (name, registry, project, image, tag, namespace_id, architecture, config_digest, size_bytes, type, labels)
		SELECT $3, 'registry.example.com', 'lib', $3, 'latest', n.id, 'x86_64', repeat('a', 72), 1, 'COMPUTE', '{}'::json FROM n RETURNING id`,
		"reg-"+name, "https://"+name+".example.com", "img-"+name).Scan(&image); err != nil {
		t.Fatal(err)
	}
	f.image = entity.NewID[entity.ImageKind](image)
	f.variant = entity.NewID[entity.RuntimeVariantKind](variant)
	f.str = entity.NewID[entity.RuntimeVariantPresetKind](str)
	f.number = entity.NewID[entity.RuntimeVariantPresetKind](number)
	return f
}
