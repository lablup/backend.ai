package migrate_test

import "testing"

const permissionTypesStep = "permission_types"

// permissionPairs lists the (type, bit) pairs of a table as `type:bit` sorted.
func permissionPairs(table string) string {
	return `SELECT string_agg(entity_type || ':' || permission, ',' ORDER BY entity_type, permission) FROM public.` + table
}

func TestPermissionTypesDeletesThePairsThatLeftTheMatrix(t *testing.T) {
	t.Parallel()
	db := openBefore(t, permissionTypesStep)
	mustExec(t, db, `INSERT INTO public.roles (id, name, scope_type, scope_id) VALUES ('0192a1b2-0410-7000-8000-0000000000a1', 'r', 'user', '0192a1b2-0410-7000-8000-0000000000a2')`)
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission) VALUES
		('0192a1b2-0410-7000-8000-0000000000a1', 'error_log', 1),
		('0192a1b2-0410-7000-8000-0000000000a1', 'entity_label', 1),
		('0192a1b2-0410-7000-8000-0000000000a1', 'entity_label', 2),
		('0192a1b2-0410-7000-8000-0000000000a1', 'kernel_group', 1),
		('0192a1b2-0410-7000-8000-0000000000a1', 'entity_extension', 1),
		('0192a1b2-0410-7000-8000-0000000000a1', 'audit_log', 1),
		('0192a1b2-0410-7000-8000-0000000000a1', 'audit_log', 2),
		('0192a1b2-0410-7000-8000-0000000000a1', 'transition_history', 1),
		('0192a1b2-0410-7000-8000-0000000000a1', 'transition_history', 4),
		('0192a1b2-0410-7000-8000-0000000000a1', 'session', 2),
		('0192a1b2-0410-7000-8000-0000000000a1', 'session_metric', 1)`)
	mustExec(t, db, `WITH p AS (INSERT INTO public.role_presets (name, scope_type) VALUES ('p', 'domain') RETURNING id)
		INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		SELECT p.id, v.t, v.b FROM p, (VALUES ('error_log', 1), ('entity_label', 2), ('kernel_group', 1), ('entity_extension', 2),
			('audit_log', 1), ('audit_log', 8), ('transition_history', 1), ('transition_history', 16), ('session', 2)) AS v(t, b)`)
	mustUpThrough(t, db, permissionTypesStep)
	wantText(t, db, "audit_log:1,session:2,session_metric:1,transition_history:1", permissionPairs("permissions"))
	wantText(t, db, "audit_log:1,session:2,transition_history:1", permissionPairs("role_permission_presets"))
}

func TestPermissionTypesChangesNothingOnAnEmptyDatabase(t *testing.T) {
	t.Parallel()
	db := openThrough(t, permissionTypesStep)
	wantText(t, db, "0", `SELECT count(*)::text FROM public.permissions WHERE entity_type IN ('error_log', 'entity_label', 'kernel_group', 'entity_extension')`)
}
