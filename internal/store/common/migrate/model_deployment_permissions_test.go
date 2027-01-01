package migrate_test

import "testing"

const modelDeploymentPermissionsStep = "model_deployment_permissions"

// A role and a preset people made take the bits of `deployment` as bits of `model_deployment`,
// with their field limits. A row that exists stays.
func TestMigration0090ModelDeploymentBitsFollowTheDeploymentBits(t *testing.T) {
	t.Parallel()
	db := openBefore(t, modelDeploymentPermissionsStep)
	const domainID = "0192a1b2-0890-7000-8000-0000000000d1"
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', $1)`, domainID)
	preset := queryID(t, db, `INSERT INTO public.role_presets (name, scope_type, updated_at) VALUES ('made', 'domain', now()) RETURNING id`)
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		VALUES ($1, 'deployment', 1), ($1, 'deployment', 2), ($1, 'model_deployment', 2)`, preset)
	role := queryID(t, db, `INSERT INTO public.roles (name, source, scope_type, scope_id, updated_at)
		VALUES ('made', 'custom', 'domain', $1, now()) RETURNING id`, domainID)
	limited := queryID(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
		VALUES ($1, 'deployment', 1, false) RETURNING id`, role)
	mustExec(t, db, `INSERT INTO public.permission_fields (permission_id, path) VALUES ($1, 'name')`, limited)

	mustUpThrough(t, db, modelDeploymentPermissionsStep)

	wantText(t, db, "1,2", `SELECT string_agg(permission::text, ',' ORDER BY permission) FROM public.role_permission_presets
		WHERE entity_type = 'model_deployment'`)
	wantText(t, db, "1 false name", `SELECT string_agg(concat_ws(' ', p.permission, p.all_fields::text, f.path), ',')
		FROM public.permissions p LEFT JOIN public.permission_fields f ON f.permission_id = p.id WHERE p.entity_type = 'model_deployment'`)
}
