package main

import "testing"

// TestMigrateStopsOnSessionSettings adds to the data one value that 0017, 0021 or 0039 stops on,
// and checks that the run names it.
func TestMigrateStopsOnSessionSettings(t *testing.T) {
	t.Parallel()
	const ghost = "33500000-0000-7000-8099-000000000005"
	network := " WHERE id = '" + networkTestID(1) + "'"
	spec := func(n int, path, value string) []string {
		return []string{"UPDATE public.session_templates SET template = jsonb_set(template, '" + path + "', '" + value +
			"') WHERE id = '" + templateTestID(n) + "'"}
	}
	template := func(n int, want string) []string { return []string{templateTestID(n), want} }
	checkStops(t, map[string]stopCase{
		"network of no project": {
			sql:     []string{"UPDATE public.networks SET project = '" + ghost + "'" + network},
			version: 17, want: []string{networkTestID(1), "no project"},
		},
		"two networks of one reference name": {
			sql:     []string{"UPDATE public.networks SET ref_name = 'made-up-net-2'" + network},
			version: 17, want: []string{"made-up-net-2"},
		},
		"session group of another domain than its project": {
			sql:     []string{"UPDATE public.session_groups SET domain_id = '" + defaultDomainID + "' WHERE id = '" + sessionGroupTestID(1) + "'"},
			version: 17, want: []string{sessionGroupTestID(1), seedProjectID},
		},
		"template with no spec": {
			sql:     []string{"UPDATE public.session_templates SET template = '{}' WHERE id = '" + templateTestID(1) + "'"},
			version: 21, want: template(1, "no spec"),
		},
		"template with no name": {
			sql: []string{"UPDATE public.session_templates SET name = NULL, template = template - 'metadata' WHERE id = '" +
				templateTestID(1) + "'"},
			version: 21, want: template(1, "no usable name"),
		},
		"template of a session type that does not exist": {
			sql: spec(1, "{spec,session_type}", `"made-up"`), version: 21, want: template(1, "made-up"),
		},
		"template with no image": {
			sql: spec(1, "{spec,kernel,image}", `""`), version: 21, want: template(1, "no kernel image"),
		},
		"template with a name that is no environment variable": {
			sql: spec(1, "{spec,kernel,environ}", `{"my.var": "1"}`), version: 21, want: template(1, "my.var"),
		},
		"template with a size that is no quantity": {
			sql: spec(1, "{spec,resources,mem}", `"many"`), version: 21, want: template(1, "many"),
		},
		"cluster template with no node": {
			sql: spec(4, "{spec,nodes}", `[]`), version: 21, want: template(4, "no nodes"),
		},
		"cluster template with no nodes key": {
			sql: []string{"UPDATE public.session_templates SET template = template #- '{spec,nodes}' WHERE id = '" +
				templateTestID(4) + "'"},
			version: 21, want: template(4, "no nodes"),
		},
		"cluster template of a node template that does not exist": {
			sql:     spec(4, "{spec,nodes}", `[{"role": "main", "replicas": 1, "session_template": "`+ghost+`"}]`),
			version: 21, want: template(4, ghost),
		},
		"fair share weight of 0 of a user": {
			sql:     []string{"UPDATE public.user_fair_shares SET weight = 0 WHERE id = '" + usageTestID(27) + "'"},
			version: 39, want: []string{"resource group s-lifo user s-user", "0 or less"},
		},
	})
}
