package permissionstore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	permissionstore "github.com/lablup/backend.ai/internal/store/api/permission"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// A user that holds a role gets its permissions; once the role is soft deleted the permissions
// do not apply.
func TestAPermissionOfADeletedRoleDoesNotApply(t *testing.T) {
	pool := dbtest.New(t)
	ctx := t.Context()
	for _, q := range []string{
		`INSERT INTO resource_policies (name, is_user_default, is_project_default, default_for_unspecified) VALUES ('user-default', true, false, 'UNLIMITED')`,
		`INSERT INTO storage_policies (name, is_user_default, is_project_default) VALUES ('user-default', true, false)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	singletons, err := rbacstore.LoadSingletons(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	s, err := permissionstore.New(permissionstore.Deps{
		Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: audit.New(), Positions: writepos.New(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var domain uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ($1, 'ready') RETURNING id`, "home-"+suffix()).Scan(&domain); err != nil {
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
	if _, err := pool.Exec(ctx, `INSERT INTO permissions (role_id, entity_type, permission) VALUES ($1, 'project', $2)`, role, int16(rbac.PermissionRead)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_user_relations (role_id, user_id) VALUES ($1, $2)`, role, user); err != nil {
		t.Fatal(err)
	}
	u := entity.NewID[entity.UserKind](user)
	got, err := permissionstore.HeldBits(ctx, s, pool, permissionstore.HeldArg{ScopeType: "domain", ScopeID: domain, UserID: u, EntityType: "project"})
	if err != nil || got != int32(rbac.PermissionRead) {
		t.Fatalf("held bits = %d, %v, want READ", got, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE roles SET state = 'deleted', deleted_at = now() WHERE id = $1`, role); err != nil {
		t.Fatal(err)
	}
	got, err = permissionstore.HeldBits(ctx, s, pool, permissionstore.HeldArg{ScopeType: "domain", ScopeID: domain, UserID: u, EntityType: "project"})
	if err != nil || got != 0 {
		t.Fatalf("held bits of a deleted role = %d, %v, want 0", got, err)
	}
}
