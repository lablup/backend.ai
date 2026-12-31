package permissionstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	permissionstore "github.com/lablup/backend.ai/internal/store/api/permission"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

func newStore(t *testing.T, pool *pgxpool.Pool) *permissionstore.Store {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := permissionstore.New(permissionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: clientipmaskingstoretest.Recorder(t), Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEveryServedOrderHasAnIndex(t *testing.T) {
	pool := dbtest.New(t)
	spec, orders := permissionstore.SpecOf(newStore(t, pool))
	searchtest.CheckOrderIndexes(t, pool, spec, orders)
}

// The held permissions are what the gate decides: the roles of a domain reach the projects of
// the domain, and a deleted role gives nothing.
func TestHeldPermissionsFollowTheScopesAboveAndSkipADeletedRole(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	for _, q := range []string{
		`UPDATE resource_policies SET is_user_default = false, is_project_default = false`,
		`UPDATE storage_policies SET is_user_default = false, is_project_default = false`,
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('user-default', true, false, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('user-default', true, false)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	s := newStore(t, pool)
	var domain uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&domain); err != nil {
		t.Fatal(err)
	}
	d := entity.NewID[entity.DomainKind](domain)
	project := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := graph.New().ProvisionGlobal(ctx, tx, d.Runtime()); err != nil {
		t.Fatal(err)
	}
	if err := graph.New().ProvisionIn(ctx, tx, project.Runtime(), []entity.RuntimeID{d.Runtime()}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	name := "u" + suffix()
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ($1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var user uuid.UUID
	err = pool.QueryRow(ctx, `INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', $1::text, false, rp.id, sp.id, 'ready'
		FROM (SELECT id FROM resource_policies LIMIT 1) rp, (SELECT id FROM storage_policies LIMIT 1) sp RETURNING id`, name, domain).Scan(&user)
	if err != nil {
		t.Fatal(err)
	}
	var role uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES ($1, 'custom', 'ready', 'domain', $2) RETURNING id`, "r-"+suffix(), domain).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'session', $2)`, role, int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, role, user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'scope_admin', $2)`, role, int16(rbac.PermissionUpdate)); err != nil {
		t.Fatal(err)
	}
	actor := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](user), Role: rbac.User}
	asks := []permission.HeldQuery{
		{ScopeType: d.Runtime().Type, ScopeID: domain, EntityType: "session"},
		{ScopeType: project.Runtime().Type, ScopeID: project.UUID(), EntityType: "session"},
		{ScopeType: project.Runtime().Type, ScopeID: project.UUID(), EntityType: "vfolder"},
		{ScopeType: d.Runtime().Type, ScopeID: domain, EntityType: permission.ScopeAdmin},
		{ScopeType: project.Runtime().Type, ScopeID: project.UUID(), EntityType: permission.ScopeAdmin},
	}
	got, err := permissionstore.HeldOf(ctx, s, pool, permissionstore.HeldAs{Actor: actor, Queries: asks})
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].Bits) != 1 || len(got[1].Bits) != 1 || len(got[2].Bits) != 0 {
		t.Fatalf("held = %+v, want READ of the session in the domain and in its project, nothing of the vfolder", got)
	}
	// scope_admin comes from the role owned by the scope itself: the domain role is not the
	// administrator of the project below.
	if len(got[3].Bits) != 1 || got[3].Bits[0] != rbac.PermissionUpdate || len(got[4].Bits) != 0 {
		t.Fatalf("held scope_admin = %+v, want UPDATE in the domain and nothing in its project", got[3:])
	}
	if _, err := pool.Exec(ctx, `UPDATE roles SET state = 'deleted', deleted_at = now() WHERE id = $1`, role); err != nil {
		t.Fatal(err)
	}
	got, err = permissionstore.HeldOf(ctx, s, pool, permissionstore.HeldAs{Actor: actor, Queries: asks})
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0].Bits)+len(got[1].Bits)+len(got[3].Bits) != 0 {
		t.Fatalf("held with a deleted role = %+v, want nothing", got)
	}
}

// A superadmin holds every operation and a monitor READ, with no role and no graph row, as the
// gate decides.
func TestHeldPermissionsOfASuperadminAndAMonitorFollowTheGate(t *testing.T) {
	pool := dbtest.New(t)
	s := newStore(t, pool)
	ask := []permission.HeldQuery{{ScopeType: entity.DomainKind{}.Type(), ScopeID: uuid.Must(uuid.NewV7()), EntityType: "session"}}
	scopeAdmin := []permission.HeldQuery{{ScopeType: entity.DomainKind{}.Type(), ScopeID: uuid.Must(uuid.NewV7()), EntityType: permission.ScopeAdmin}}
	for _, c := range []struct {
		role rbac.SystemRole
		want int
	}{{rbac.Superadmin, len(permission.Bits())}, {rbac.Monitor, 1}} {
		actor := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: c.role}
		got, err := permissionstore.HeldOf(t.Context(), s, pool, permissionstore.HeldAs{Actor: actor, Queries: ask})
		if err != nil {
			t.Fatal(err)
		}
		if len(got[0].Bits) != c.want {
			t.Errorf("role %d holds %v, want %d operations", c.role, got[0].Bits, c.want)
		}
		got, err = permissionstore.HeldOf(t.Context(), s, pool, permissionstore.HeldAs{Actor: actor, Queries: scopeAdmin})
		if err != nil {
			t.Fatal(err)
		}
		if len(got[0].Bits) != 0 {
			t.Errorf("role %d holds %v of scope_admin, want none without a role of the scope", c.role, got[0].Bits)
		}
	}
}
