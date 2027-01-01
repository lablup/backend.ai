package migrate_test

import "testing"

const modelDeploymentsStep = "model_deployments"

func TestMigration0084ModelDeploymentIsAddedToTheSeedPresetsAndTheirRoles(t *testing.T) {
	t.Parallel()
	db := openBefore(t, modelDeploymentsStep)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type, updated_at) VALUES
		('0192a1b2-0840-7000-8000-0000000000b1', 'domain_admin', 'domain', '2020-01-01 00:00:00+00'),
		('0192a1b2-0840-7000-8000-0000000000b2', 'project_admin', 'project', '2020-01-01 00:00:00+00'),
		('0192a1b2-0840-7000-8000-0000000000b3', 'project_member', 'project', '2020-01-01 00:00:00+00'),
		('0192a1b2-0840-7000-8000-0000000000b4', 'user_owner', 'user', '2020-01-01 00:00:00+00'),
		('0192a1b2-0840-7000-8000-0000000000b5', 'domain_member', 'domain', '2020-01-01 00:00:00+00')`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
		('domain', '0192a1b2-0840-7000-8000-0000000000d1'), ('project', '0192a1b2-0840-7000-8000-0000000000d2')`)
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id, updated_at) VALUES
		('0192a1b2-0840-7000-8000-0000000000c1', 'da', 'system', 'domain', '0192a1b2-0840-7000-8000-0000000000d1', '0192a1b2-0840-7000-8000-0000000000b1', '2020-01-01 00:00:00+00'),
		('0192a1b2-0840-7000-8000-0000000000c3', 'pm', 'system', 'project', '0192a1b2-0840-7000-8000-0000000000d2', '0192a1b2-0840-7000-8000-0000000000b3', '2020-01-01 00:00:00+00'),
		('0192a1b2-0840-7000-8000-0000000000c5', 'dm', 'system', 'domain', '0192a1b2-0840-7000-8000-0000000000d1', '0192a1b2-0840-7000-8000-0000000000b5', '2020-01-01 00:00:00+00')`)
	mustUpThrough(t, db, modelDeploymentsStep)
	wantText(t, db, "domain_admin:31,project_admin:31,project_member:4,user_owner:31",
		`SELECT string_agg(name || ':' || bits, ',' ORDER BY name) FROM (
			SELECT p.name, sum(rp.permission) AS bits FROM public.role_permission_presets rp
			JOIN public.role_presets p ON p.id = rp.role_preset_id WHERE rp.entity_type = 'model_deployment' GROUP BY p.name) AS x`)
	wantText(t, db, "da:31,pm:4",
		`SELECT string_agg(name || ':' || bits, ',' ORDER BY name) FROM (
			SELECT r.name, sum(x.permission) AS bits FROM public.permissions x
			JOIN public.roles r ON r.id = x.role_id WHERE x.entity_type = 'model_deployment' GROUP BY r.name) AS y`)
	wantText(t, db, "da:true,dm:false,pm:true",
		`SELECT string_agg(name || ':' || (updated_at > '2021-01-01')::text, ',' ORDER BY name) FROM public.roles`)
}
