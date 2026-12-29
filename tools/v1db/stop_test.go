package main

import "testing"

// TestMigrateStops adds to the data one kind of value the migrations of the accounts and the
// permissions stop on (migrations/docs/upgrade.md), and checks that the run names it.
func TestMigrateStops(t *testing.T) {
	t.Parallel()
	const (
		policy = "UPDATE public.keypair_resource_policies SET "
		long   = "repeat('p', 250)"
	)
	checkStops(t, map[string]stopCase{
		"slot that is no slot type": {
			sql:     []string{policy + `total_resource_slots = '{"made.up": "1"}' WHERE name = 'zero'`},
			version: 34, want: []string{"zero", "made.up"},
		},
		"quantity that is not a number": {
			sql:     []string{policy + `total_resource_slots = '{"cpu": "many"}' WHERE name = 'zero'`},
			version: 34, want: []string{"zero", "many"},
		},
		"quantity too large": {
			sql:     []string{policy + `total_resource_slots = '{"cpu": "1000000000000000000"}' WHERE name = 'zero'`},
			version: 34, want: []string{"zero", "too large"},
		},
		"user with no keypair and no default policy": {
			sql:     []string{policy + "is_default = false"},
			version: 34, want: []string{"no keypair resource policy for the users", "monitor"},
		},
		"one resource policy name from two policies": {
			sql: []string{
				keypairPolicyCopy("'default-negative'", "zero"),
				"UPDATE public.keypairs SET resource_policy = 'default-negative' WHERE resource_policy = 'zero'",
				"UPDATE public.keypairs SET resource_policy = 'default' WHERE resource_policy = 'negative'",
			},
			version: 34, want: []string{"resource policy name default-negative"},
		},
		"resource policy name over 256 characters": {
			// Two user policies with one long keypair policy join their names.
			sql: []string{
				keypairPolicyCopy(long, "negative"),
				"UPDATE public.keypairs SET resource_policy = " + long +
					" WHERE access_key IN ('AKIATEST000000000001', 'AKIATEST000000000003')",
			},
			version: 34, want: []string{"longer than 256 characters"},
		},
		"one storage policy name from two policies": {
			sql: []string{`INSERT INTO public.user_resource_policies (name, max_vfolder_count, max_quota_scope_size,
    max_session_count_per_model_session, max_customized_image_count) VALUES ('project-unused', 1, 1, 1, 1)`},
			version: 35, want: []string{"storage policy name project-unused"},
		},
		"project with dotfiles and no file": {
			sql:     []string{`UPDATE public.groups SET dotfiles = '\x01' WHERE name = 'bounded'`},
			version: 42, want: []string{testID(projectKind, 13), "bounded"},
		},
		"project type": {
			sql:     []string{"UPDATE public.groups SET type = 'made-up' WHERE name = 'bounded'"},
			version: 42, want: []string{testID(projectKind, 13), "made-up"},
		},
		"project status": {
			sql:     []string{"UPDATE public.groups SET status = 'made-up' WHERE name = 'bounded'"},
			version: 42, want: []string{testID(projectKind, 13), "made-up"},
		},
		"role status": {
			sql:     []string{"UPDATE public.roles SET status = 'made-up' WHERE name = 'custom'"},
			version: 43, want: []string{testID(roleKind, 1), "made-up"},
		},
		"role source": {
			sql:     []string{"UPDATE public.roles SET source = 'made-up' WHERE name = 'custom'"},
			version: 43, want: []string{testID(roleKind, 1), "made-up"},
		},
		"role name template": {
			sql:     []string{"UPDATE public.role_presets SET role_name_template = '{{ user.name }}' WHERE name = 'domain_admin'"},
			version: 43, want: []string{testID(presetKind, 1), "user.name"},
		},
		"owner assignment outside a project": {
			sql:     []string{"UPDATE public.role_presets SET auto_assign_to_owner = true WHERE name = 'domain_admin'"},
			version: 43, want: []string{testID(presetKind, 1), "domain_admin"},
		},
		"negative preset permission": {
			sql:     []string{"UPDATE public.role_permission_presets SET permission = -1"},
			version: 43, want: []string{"negative permission"},
		},
		"admin whose domain role was deleted": {
			sql:     []string{"UPDATE public.roles SET status = 'deleted', deleted_at = now() WHERE name = 'default-admin'"},
			version: 79, want: []string{testID(userKind, 4), "domain-admin"},
		},
		"storage policy name over 256 characters": {
			sql: []string{`INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size,
    max_network_count) VALUES (` + long + `, 1, 1, 1)`},
			version: 35, want: []string{"storage policy name", "longer than 256 characters"},
		},
		"admin whose domain has no preset": {
			sql:     []string{"UPDATE public.role_presets SET name = 'renamed' WHERE name = 'domain_admin'"},
			version: 79, want: []string{testID(userKind, 5), "other-admin"},
		},
		"admin whose domain has no node": {
			sql:     []string{"DELETE FROM public.virtual_entities WHERE entity_type = 'domain' AND entity_id = '" + otherDomainID + "'"},
			version: 79, want: []string{testID(userKind, 5), "other-admin"},
		},
	})
}

// keypairPolicyCopy adds a keypair policy of name, an SQL expression, with the values of from.
func keypairPolicyCopy(name, from string) string {
	return `INSERT INTO public.keypair_resource_policies (name, default_for_unspecified, total_resource_slots,
    max_concurrent_sessions, max_containers_per_session, idle_timeout, allowed_vfolder_hosts)
SELECT ` + name + `, default_for_unspecified, total_resource_slots, max_concurrent_sessions,
    max_containers_per_session, idle_timeout, allowed_vfolder_hosts
FROM public.keypair_resource_policies WHERE name = '` + from + `'`
}
