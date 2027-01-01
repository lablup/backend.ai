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
		mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '0192a1b2-0790-7000-8000-000000000001')`)
		mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192a1b2-0790-7000-8000-000000000002', 'domain_admin', 'domain')`)
		mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id) VALUES
			('0192a1b2-0790-7000-8000-000000000003', 'domain_admin-d1', 'system', 'domain', '0192a1b2-0790-7000-8000-000000000001', '0192a1b2-0790-7000-8000-000000000002')`)
	}
	mustExec(t, db, `INSERT INTO public.users (id, username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT v.id::uuid, v.name, v.name || '@example.com', '0192a1b2-0790-7000-8000-000000000001', v.role, NULL, false,
			(SELECT id FROM public.resource_policies WHERE is_user_default), (SELECT id FROM public.storage_policies WHERE is_user_default)
		FROM (VALUES ('0192a1b2-0790-7000-8000-0000000000a1', 'boss', 'admin'), ('0192a1b2-0790-7000-8000-0000000000a2', 'plain', 'user'),
			('0192a1b2-0790-7000-8000-0000000000a3', 'root', 'superadmin'), ('0192a1b2-0790-7000-8000-0000000000a4', 'watch', 'monitor')) AS v(id, name, role)`)
	return db
}

func TestMigration0079AdminUsersBecomeUsersWithTheDomainAdminRole(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, true)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	wantText(t, db, "boss:user,plain:user,root:superadmin,watch:monitor", `SELECT string_agg(username || ':' || role, ',' ORDER BY username) FROM public.users`)
	wantText(t, db, "boss", `SELECT string_agg(u.username, ',') FROM public.role_user_relations ur JOIN public.users u ON u.id = ur.user_id`)
	wantText(t, db, "0192a1b2-0790-7000-8000-000000000003", `SELECT role_id::text FROM public.role_user_relations`)
	wantText(t, db, "true", `SELECT (updated_at > now() - interval '1 hour')::text FROM public.users WHERE username = 'boss'`)
	if _, err := db.ExecContext(t.Context(), `UPDATE public.users SET role = 'admin' WHERE username = 'plain'`); err == nil {
		t.Error("users.role accepts admin")
	}
}

func TestMigration0079AnAdminUserWhoseDomainHasNoDomainAdminRoleStopsTheMigration(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, false)
	err := upThrough(t, db, adminRoleDeprecationStep)
	wantError(t, err, "no ready role of the preset domain_admin", "0192a1b2-0790-7000-8000-0000000000a1", "manager seed apply")
	wantText(t, db, "admin", `SELECT role FROM public.users WHERE username = 'boss'`)
}

func TestMigration0079TheLoginMethodInstancesLoseTheRoleColumns(t *testing.T) {
	t.Parallel()
	db := openThrough(t, adminRoleDeprecationStep)
	wantText(t, db, "0", `SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'auth_providers' AND column_name IN ('role_cap', 'create_role')`)
	mustExec(t, db, `INSERT INTO public.auth_providers (slug, kind, name) VALUES ('corp', 'oidc', 'Corp')`)
	if _, err := db.ExecContext(t.Context(), `UPDATE public.auth_providers SET provisioning = 'create' WHERE slug = 'corp'`); err == nil || !strings.Contains(err.Error(), "ck_auth_providers_create_template") {
		t.Errorf("provisioning create with no template = %v, want ck_auth_providers_create_template", err)
	}
}

// An admin user that is not ready does not need the role: the migration passes, the user becomes
// a user and gets no role.
func TestMigration0079ADeletedAdminUserNeedsNoRole(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, false)
	mustExec(t, db, `UPDATE public.users SET state = 'deleted', deleted_at = now() WHERE username = 'boss'`)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	wantText(t, db, "user", `SELECT role FROM public.users WHERE username = 'boss'`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.role_user_relations`)
}

// A role made from a preset of another scope type or a deleted preset is not the domain_admin role.
func TestMigration0079APresetOfAnotherScopeTypeIsNotTheDomainAdminRole(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, true)
	mustExec(t, db, `UPDATE public.role_presets SET scope_type = 'project'`)
	wantError(t, upThrough(t, db, adminRoleDeprecationStep), "no ready role of the preset domain_admin")
}

// The migration that adds scope_admin to the roles of domain_admin applies before this one, so a
// domain_admin role has scope_admin UPDATE once this file has applied.
func TestMigration0079TheDomainAdminRoleHasScopeAdminAfterTheAdminRoleDeprecation(t *testing.T) {
	t.Parallel()
	db := openBefore(t, "scope_admin")
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '0192a1b2-0790-7000-8000-000000000001')`)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192a1b2-0790-7000-8000-000000000002', 'domain_admin', 'domain')`)
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id) VALUES
		('0192a1b2-0790-7000-8000-000000000003', 'domain_admin-d1', 'system', 'domain', '0192a1b2-0790-7000-8000-000000000001', '0192a1b2-0790-7000-8000-000000000002')`)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	wantText(t, db, "scope_admin:2", `SELECT string_agg(entity_type || ':' || permission, ',') FROM public.permissions WHERE role_id = '0192a1b2-0790-7000-8000-000000000003'`)
}

// A domain without the role gets one made from the preset, as the creation of a domain makes it:
// the name from the template, the graph rows and the permissions of the preset.
func TestMigration0079ADomainWithoutTheDomainAdminRoleGetsOneFromThePreset(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, false)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '0192a1b2-0790-7000-8000-000000000001')`)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, role_name_template, scope_type, auto_assign) VALUES ('0192a1b2-0790-7000-8000-000000000002', 'domain_admin', '{{ scope.name }}-admin', 'domain', true)`)
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
		('0192a1b2-0790-7000-8000-000000000002', 'scope_admin', 2), ('0192a1b2-0790-7000-8000-000000000002', 'session', 1)`)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	wantText(t, db, "d1-admin|system|ready|true|0192a1b2-0790-7000-8000-000000000002|domain|0192a1b2-0790-7000-8000-000000000001",
		`SELECT name || '|' || source || '|' || state || '|' || auto_assign || '|' || role_preset_id || '|' || scope_type || '|' || scope_id FROM public.roles`)
	wantText(t, db, "scope_admin:2:true,session:1:true",
		`SELECT string_agg(entity_type || ':' || permission || ':' || all_fields, ',' ORDER BY entity_type) FROM public.permissions`)
	wantText(t, db, "boss", `SELECT string_agg(u.username, ',') FROM public.role_user_relations ur JOIN public.users u ON u.id = ur.user_id`)
	// The role is a graph node that owns and governs itself, and the domain owns and governs it.
	wantText(t, db, "1", `SELECT count(*)::text FROM public.virtual_entities WHERE entity_type = 'role'`)
	wantText(t, db, "true,true", `SELECT string_agg((EXISTS (SELECT 1 FROM public.entity_memberships m
			WHERE m.virtual_entity_id = c.owner AND m.member_entity_id = rn.id AND NOT m.capped))::text, ',' ORDER BY c.n)
		FROM public.virtual_entities rn
		CROSS JOIN LATERAL (VALUES (1, rn.id), (2, (SELECT id FROM public.virtual_entities WHERE entity_type = 'domain'))) AS c(n, owner)
		WHERE rn.entity_type = 'role'`)
	wantText(t, db, "true,true", `SELECT string_agg((EXISTS (SELECT 1 FROM public.scope_bindings b
			WHERE b.virtual_entity_id = rn.id AND b.scope_entity_id = c.scope))::text, ',' ORDER BY c.n)
		FROM public.virtual_entities rn
		CROSS JOIN LATERAL (VALUES (1, rn.id), (2, (SELECT id FROM public.virtual_entities WHERE entity_type = 'domain'))) AS c(n, scope)
		WHERE rn.entity_type = 'role'`)
}

// A domain that has the role keeps it and gets no second one.
func TestMigration0079ADomainWithTheDomainAdminRoleGetsNoSecondRole(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, true)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	wantText(t, db, "1", `SELECT count(*)::text FROM public.roles`)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.virtual_entities WHERE entity_type = 'role'`)
}

// A deleted role of the preset is not made again and not restored: the unique index of (preset,
// scope) counts it, and the user deleted it. The migration stops and names the admin user.
func TestMigration0079ADeletedDomainAdminRoleStopsTheMigrationAndIsNotRestored(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, true)
	mustExec(t, db, `UPDATE public.roles SET state = 'deleted', deleted_at = now()`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '0192a1b2-0790-7000-8000-000000000001') ON CONFLICT DO NOTHING`)
	err := upThrough(t, db, adminRoleDeprecationStep)
	wantError(t, err, "restore the deleted domain_admin role", "set users.role to user", "0192a1b2-0790-7000-8000-0000000000a1")
	wantText(t, db, "deleted", `SELECT state FROM public.roles`)
	wantText(t, db, "admin", `SELECT role FROM public.users WHERE username = 'boss'`)
}

// The two ways the message names that need no seed pass the check: restoring the role, and
// setting the role of the listed user to user.
func TestMigration0079TheWaysTheStopMessageNamesPassTheCheck(t *testing.T) {
	t.Parallel()
	for name, fix := range map[string]string{
		"restore the role": `UPDATE public.roles SET state = 'ready', deleted_at = NULL`,
		"set users.role":   `UPDATE public.users SET role = 'user' WHERE username = 'boss'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := adminFixture(t, true)
			mustExec(t, db, `UPDATE public.roles SET state = 'deleted', deleted_at = now()`)
			if err := upThrough(t, db, adminRoleDeprecationStep); err == nil {
				t.Fatal("the migration passed with a deleted role")
			}
			mustExec(t, db, fix)
			mustUpThrough(t, db, adminRoleDeprecationStep)
			wantText(t, db, "user", `SELECT role FROM public.users WHERE username = 'boss'`)
		})
	}
}

// Each ready preset of the name that fits the domain gets a role, as the creation of a domain
// makes them: a preset of every domain with no template is named by the preset and the domain id,
// and a preset of the domain with a template by the template.
func TestMigration0079EachFittingPresetGetsARoleInTheDomain(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, false)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '0192a1b2-0790-7000-8000-000000000001')`)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, role_name_template, scope_type, scope_id) VALUES
		('0192a1b2-0790-7000-8000-000000000002', 'domain_admin', NULL, 'domain', NULL),
		('0192a1b2-0790-7000-8000-000000000004', 'domain_admin', '  {{scope.type}}:{{ scope.name }}:{{ scope.owner }}  ', 'domain', '0192a1b2-0790-7000-8000-000000000001'),
		('0192a1b2-0790-7000-8000-000000000005', 'domain_admin', '{{ scope.type }}:{{ scope.name }}', 'domain', '0192a1b2-0790-7000-8000-000000000009')`)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	// The template of the second preset names an unknown variable, so it falls back; the third
	// preset belongs to another domain and gets no role.
	wantText(t, db, "domain-0192a1b2-role,domain_admin-0192a1b2", `SELECT string_agg(name, ',' ORDER BY name) FROM public.roles`)
	wantText(t, db, "2", `SELECT count(*)::text FROM public.role_user_relations`)
}

func TestMigration0079ARoleNameTemplateIsReplacedInOnePass(t *testing.T) {
	t.Parallel()
	db := adminFixture(t, false)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', '0192a1b2-0790-7000-8000-000000000001')`)
	mustExec(t, db, `UPDATE public.domains SET name = '{{ scope.id }}\x' WHERE id = '0192a1b2-0790-7000-8000-000000000001'`)
	mustExec(t, db, `INSERT INTO public.role_presets (name, role_name_template, scope_type) VALUES ('domain_admin', E'\t{{scope.type}}:{{ scope.name }}\n', 'domain')`)
	mustUpThrough(t, db, adminRoleDeprecationStep)
	// A placeholder in the domain name is not replaced again: the name keeps `{{`, so the role
	// falls back to the generated name, as the Go side does.
	wantText(t, db, "domain-0192a1b2-role", `SELECT name FROM public.roles`)
}
