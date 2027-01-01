package migrate_test

import "testing"

const scopeAdminStep = "scope_admin"

func TestMigration0078ScopeAdminIsAddedToTheAdminPresetsAndTheirRoles(t *testing.T) {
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

// The rows main leaves: every bit on the admin presets and roles, and a renamed page permission
// on a role of a user scope. Only UPDATE in a domain or a project stays.
func TestMigration0078ScopeAdminRowsOfMainThatDoNotFitAreDeleted(t *testing.T) {
	t.Parallel()
	db := openBefore(t, scopeAdminStep)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type, updated_at) VALUES
		('0192a1b2-0410-7000-8000-0000000000b1', 'domain_admin', 'domain', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000b3', 'domain_member', 'domain', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000b4', 'mine', 'user', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000b5', 'untouched', 'domain', '2020-01-01 00:00:00+00')`)
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
		('0192a1b2-0410-7000-8000-0000000000b1', 'scope_admin', 1), ('0192a1b2-0410-7000-8000-0000000000b1', 'scope_admin', 2),
		('0192a1b2-0410-7000-8000-0000000000b1', 'scope_admin', 4), ('0192a1b2-0410-7000-8000-0000000000b3', 'scope_admin', 2),
		('0192a1b2-0410-7000-8000-0000000000b4', 'scope_admin', 2), ('0192a1b2-0410-7000-8000-0000000000b5', 'session', 1)`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES
		('domain', '0192a1b2-0410-7000-8000-0000000000d1'), ('user', '0192a1b2-0410-7000-8000-0000000000d3')`)
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, scope_type, scope_id, role_preset_id, updated_at) VALUES
		('0192a1b2-0410-7000-8000-0000000000c1', 'da', 'system', 'domain', '0192a1b2-0410-7000-8000-0000000000d1', '0192a1b2-0410-7000-8000-0000000000b1', '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000c5', 'mine', 'custom', 'user', '0192a1b2-0410-7000-8000-0000000000d3', NULL, '2020-01-01 00:00:00+00'),
		('0192a1b2-0410-7000-8000-0000000000c6', 'untouched', 'custom', 'domain', '0192a1b2-0410-7000-8000-0000000000d1', NULL, '2020-01-01 00:00:00+00')`)
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission) VALUES
		('0192a1b2-0410-7000-8000-0000000000c1', 'scope_admin', 1), ('0192a1b2-0410-7000-8000-0000000000c1', 'scope_admin', 2),
		('0192a1b2-0410-7000-8000-0000000000c1', 'scope_admin', 16), ('0192a1b2-0410-7000-8000-0000000000c5', 'scope_admin', 2),
		('0192a1b2-0410-7000-8000-0000000000c6', 'session', 1)`)
	mustUpThrough(t, db, scopeAdminStep)
	wantText(t, db, "domain_admin:scope_admin:2,domain_member:scope_admin:2,untouched:session:1",
		`SELECT string_agg(p.name || ':' || rp.entity_type || ':' || rp.permission, ',' ORDER BY p.name)
		 FROM public.role_permission_presets rp JOIN public.role_presets p ON p.id = rp.role_preset_id`)
	wantText(t, db, "da:scope_admin:2,untouched:session:1",
		`SELECT string_agg(r.name || ':' || x.entity_type || ':' || x.permission, ',' ORDER BY r.name)
		 FROM public.permissions x JOIN public.roles r ON r.id = x.role_id`)
	wantText(t, db, "da:true,mine:true,untouched:false",
		`SELECT string_agg(name || ':' || (updated_at > '2021-01-01')::text, ',' ORDER BY name) FROM public.roles`)
	wantText(t, db, "domain_admin:true,domain_member:false,mine:true,untouched:false",
		`SELECT string_agg(name || ':' || (updated_at > '2021-01-01')::text, ',' ORDER BY name) FROM public.role_presets`)
}
