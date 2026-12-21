package migrate_test

import "testing"

const scopeAdminStep = "scope_admin"

func TestScopeAdminIsAddedToTheAdminPresetsAndTheirRoles(t *testing.T) {
	t.Parallel()
	db := openBefore(t, scopeAdminStep)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type, updated_at) VALUES
		('0192a1b2-0410-7000-8000-0000000000b1', 'domain_admin', 'domain', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000b2', 'project_admin', 'project', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000b3', 'domain_member', 'domain', '2020-01-01 00:00:00+00')`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
		('domain', '0192a1b2-0410-7000-8000-0000000000d1'), ('project', '0192a1b2-0410-7000-8000-0000000000d2')`)
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id, updated_at) VALUES
		('0192a1b2-0410-7000-8000-0000000000c1', 'da', 'system', 'domain', '0192a1b2-0410-7000-8000-0000000000d1', '0192a1b2-0410-7000-8000-0000000000b1', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000c2', 'pa', 'system', 'project', '0192a1b2-0410-7000-8000-0000000000d2', '0192a1b2-0410-7000-8000-0000000000b2', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000c3', 'dm', 'system', 'domain', '0192a1b2-0410-7000-8000-0000000000d1', '0192a1b2-0410-7000-8000-0000000000b3', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000c4', 'custom', 'custom', 'domain', '0192a1b2-0410-7000-8000-0000000000d1', NULL, '2020-01-01 00:00:00+00')`)
	mustUpThrough(t, db, scopeAdminStep)
	wantText(t, db, "domain_admin:scope_admin:2,project_admin:scope_admin:2",
		`SELECT string_agg(p.name || ':' || rp.entity_type || ':' || rp.permission, ',' ORDER BY p.name)
		 FROM public.role_permission_presets rp JOIN public.role_presets p ON p.id = rp.role_preset_id`)
	wantText(t, db, "da:scope_admin:2,pa:scope_admin:2",
		`SELECT string_agg(r.name || ':' || x.entity_type || ':' || x.permission, ',' ORDER BY r.name)
		 FROM public.permissions x JOIN public.roles r ON r.id = x.role_id`)
	wantText(t, db, "custom:false,da:true,dm:false,pa:true",
		`SELECT string_agg(name || ':' || (updated_at > '2021-01-01')::text, ',' ORDER BY name) FROM public.roles`)
}
