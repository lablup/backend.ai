package migrate_test

import "testing"

const danglingFieldPermissionsStep = "dangling_field_permissions"

func TestMigration0087DanglingFieldPermissionsAreDeletedFromRolesAndPresets(t *testing.T) {
	t.Parallel()
	db := openBefore(t, danglingFieldPermissionsStep)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
		('user', '0192a1b2-0870-7000-8000-0000000000a2'), ('user', '0192a1b2-0870-7000-8000-0000000000a4'),
		('user', '0192a1b2-0870-7000-8000-0000000000a6')`)
	// A custom role with other permissions, one with removed ones only and one with none.
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, updated_at) VALUES
		('0192a1b2-0870-7000-8000-0000000000a1', 'mixed', 'custom', 'user', '0192a1b2-0870-7000-8000-0000000000a2', '2020-01-01 00:00:00+00'),
		('0192a1b2-0870-7000-8000-0000000000a3', 'only', 'custom', 'user', '0192a1b2-0870-7000-8000-0000000000a4', '2020-01-01 00:00:00+00'),
		('0192a1b2-0870-7000-8000-0000000000a5', 'kept', 'custom', 'user', '0192a1b2-0870-7000-8000-0000000000a6', '2020-01-01 00:00:00+00')`)
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission) VALUES
		('0192a1b2-0870-7000-8000-0000000000a1', 'audit_log', 1),
		('0192a1b2-0870-7000-8000-0000000000a1', 'transition_history', 1),
		('0192a1b2-0870-7000-8000-0000000000a1', 'session_metric', 1),
		('0192a1b2-0870-7000-8000-0000000000a1', 'agent_metric', 1),
		('0192a1b2-0870-7000-8000-0000000000a1', 'session', 1),
		('0192a1b2-0870-7000-8000-0000000000a1', 'agent', 2),
		('0192a1b2-0870-7000-8000-0000000000a3', 'audit_log', 1),
		('0192a1b2-0870-7000-8000-0000000000a5', 'session', 1)`)
	mustExec(t, db, `INSERT INTO public.role_presets (name, scope_type, updated_at) VALUES ('kept', 'domain', '2020-01-01 00:00:00+00')`)
	mustExec(t, db, `WITH p AS (INSERT INTO public.role_presets (name, scope_type, updated_at) VALUES ('custom', 'domain', '2020-01-01 00:00:00+00') RETURNING id)
		INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		SELECT p.id, v.t, v.b FROM p, (VALUES ('audit_log', 1), ('transition_history', 1), ('session_metric', 1), ('agent_metric', 1), ('session', 1)) AS v(t, b)`)
	mustUpThrough(t, db, danglingFieldPermissionsStep)
	wantText(t, db, "agent:2,session:1,session:1", permissionPairs("permissions"))
	wantText(t, db, "session:1", permissionPairs("role_permission_presets"))
	wantText(t, db, "kept:false,mixed:true,only:true", `SELECT string_agg(name || ':' || (updated_at > '2021-01-01')::text, ',' ORDER BY name) FROM public.roles`)
	wantText(t, db, "custom:true,kept:false", `SELECT string_agg(name || ':' || (updated_at > '2021-01-01')::text, ',' ORDER BY name) FROM public.role_presets WHERE name IN ('kept', 'custom')`)
}
