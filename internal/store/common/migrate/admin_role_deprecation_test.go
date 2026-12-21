package migrate_test

import (
	"database/sql"
	"strings"
	"testing"
)

const adminRoleDeprecationStep = "admin_role_deprecation"

// adminFixture adds a domain with a role made from the preset domain_admin (withRole) and an
// admin and a user in it.
func adminFixture(t *testing.T, withRole bool) *sql.DB {
	t.Helper()
	db := openBefore(t, adminRoleDeprecationStep)
	mustExec(t, db, `INSERT INTO public.domains (id, name, state) VALUES ('0192a1b2-0790-7000-8000-000000000001', 'd1', 'ready')`)
	if withRole {
		mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192a1b2-0790-7000-8000-000000000002', 'domain_admin', 'domain')`)
		mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id) VALUES
			('0192a1b2-0790-7000-8000-000000000003', 'domain_admin-d1', 'system', 'domain', '0192a1b2-0790-7000-8000-000000000001', '0192a1b2-0790-7000-8000-000000000002')`)
	}
	mustExec(t, db, `INSERT INTO public.users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT v.id::uuid, v.name, v.name || '@example.com', '0192a1b2-0790-7000-8000-000000000001', v.role, 'default', false,
			(SELECT id FROM public.resource_policies WHERE is_user_default), (SELECT id FROM public.storage_policies WHERE is_user_default)
		FROM (VALUES ('0192a1b2-0790-7000-8000-0000000000a1', 'boss', 'admin'), ('0192a1b2-0790-7000-8000-0000000000a2', 'plain', 'user')) AS v(id, name, role)`)
	return db
}

func TestAdminUsersBecomeUsersWithTheDomainAdminRole(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, true)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	wantText(t, db, "boss:user,plain:user", `SELECT string_agg(username || ':' || role, ',' ORDER BY username) FROM public.users`)
	wantText(t, db, "boss", `SELECT string_agg(u.username, ',') FROM public.role_user_relations ur JOIN public.users u ON u.id = ur.user_id`)
	wantText(t, db, "0192a1b2-0790-7000-8000-000000000003", `SELECT role_id::text FROM public.role_user_relations`)
	if _, err := db.ExecContext(t.Context(), `UPDATE public.users SET role = 'admin' WHERE username = 'plain'`); err == nil {
		t.Error("users.role accepts admin")
	}
}

func TestAnAdminUserWhoseDomainHasNoDomainAdminRoleStopsTheMigration(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, false)
	err := upThrough(t, db, adminRoleDeprecationStep)
	wantError(t, err, "no ready role of the preset domain_admin", "0192a1b2-0790-7000-8000-0000000000a1")
	wantText(t, db, "admin", `SELECT role FROM public.users WHERE username = 'boss'`)
}

func TestTheLoginMethodInstancesLoseTheRoleColumns(t *testing.T) {
	t.Parallel()
	db := openThrough(t, adminRoleDeprecationStep)
	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'auth_providers' AND column_name IN ('role_cap', 'create_role')`)
	mustExec(t, db, `INSERT INTO public.auth_providers (slug, kind, name) VALUES ('corp', 'oidc', 'Corp')`)
	if _, err := db.ExecContext(t.Context(), `UPDATE public.auth_providers SET provisioning = 'create' WHERE slug = 'corp'`); err == nil || !strings.Contains(err.Error(), "ck_auth_providers_create_template") {
		t.Errorf("provisioning create with no template = %v, want ck_auth_providers_create_template", err)
	}
}
