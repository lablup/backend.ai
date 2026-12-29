package main

import "strings"

// The roles of v1. The values and their ranges are from 26.10.3:
// src/ai/backend/manager/models/rbac_models/role/row.py (name up to 64 characters, status and
// source), rbac_models/permission/permission.py (one bit a row: 1, 2, 4, 8, 16),
// rbac_models/role_preset/row.py and rbac_models/user_role/row.py. 0041, 0043, 0077, 0078 and
// 0087 change the permission types, 0043 the states and the tables, 0079 gives the admin users
// the role of the preset domain_admin.

func roleArea() area {
	adminPreset := testID(presetKind, 1)
	rows := []row{
		{
			name: "preset domain_admin", table: "role_presets",
			// As the preset of a new install, with no name template.
			values: values{"id": adminPreset, "name": "domain_admin", "scope_type": "domain"},
			want:   []want{{table: "role_presets", key: values{"id": adminPreset}, values: values{"state": "ready"}}},
		},
		{
			// The preset of one domain, which names its role with a template.
			name: "preset domain_admin of a domain", table: "role_presets",
			values: values{
				"id": testID(presetKind, 3), "name": "domain_admin", "scope_type": "domain", "scope_id": templatedDomainID,
				"role_name_template": "{{ scope.name }}-admin",
			},
			want: []want{{table: "roles", key: values{"role_preset_id": testID(presetKind, 3)}, values: values{"name": "templated-admin"}}},
		},
		{
			name: "deleted preset", table: "role_presets",
			values: values{"id": testID(presetKind, 2), "name": "old", "scope_type": "project", "auto_assign_to_owner": true, "deleted_at": ago(0)},
			want:   []want{{table: "role_presets", key: values{"id": testID(presetKind, 2)}, values: values{"state": "deleted"}}},
		},
		{
			// A row of several bits becomes a row of each.
			name: "preset permission of three bits", table: "role_permission_presets",
			values: values{"role_preset_id": adminPreset, "entity_type": "vfolder", "permission": 7},
			want: []want{
				{table: "role_permission_presets", key: values{"role_preset_id": adminPreset, "entity_type": "vfolder", "permission": 1}},
				{table: "role_permission_presets", key: values{"role_preset_id": adminPreset, "entity_type": "vfolder", "permission": 2}},
				{table: "role_permission_presets", key: values{"role_preset_id": adminPreset, "entity_type": "vfolder", "permission": 4}},
				{table: "role_permission_presets", key: values{"role_preset_id": adminPreset, "entity_type": "vfolder", "permission": 7}, gone: "0043 keeps one bit a row"},
			},
		},
	}
	role := func(n int, name string, set, after values) {
		v := values{"id": testID(roleKind, n), "name": name, "source": "custom", "scope_type": "domain", "scope_id": defaultDomainID}
		for k, x := range set {
			v[k] = x
		}
		rows = append(rows, row{
			name: name, table: "roles", values: v,
			want: []want{{table: "roles", key: values{"id": testID(roleKind, n)}, values: after}},
		})
		rows = append(rows, entityRows(name, "role", testID(roleKind, n), defaultDomainID)...)
	}
	role(1, "custom", values{"description": "made up"}, values{"name": "custom", "description": "made up", "state": "ready", "source": "custom"})
	role(2, "Custom", values{"description": nil, "source": "system"}, values{"description": nil, "source": "system", "state": "ready"})
	role(3, strings.Repeat("역", 64), values{"description": "", "status": "inactive"}, values{"description": "", "state": "deleted"})
	role(4, "deleted", values{"status": "deleted", "deleted_at": ago(0)}, values{"state": "deleted"})
	role(5, "default-admin", values{"source": "system", "role_preset_id": adminPreset}, values{"state": "ready", "role_preset_id": adminPreset})

	custom := testID(roleKind, 1)
	// permission is a permission of the role custom and what is left of its type.
	permission := func(entityType string, bit int, after ...want) {
		rows = append(rows, row{
			name: entityType, table: "permissions",
			values: values{"role_id": custom, "entity_type": entityType, "permission": bit},
			want:   after,
		})
	}
	has := func(entityType string, bit int) want {
		return want{table: "permissions", key: values{"role_id": custom, "entity_type": entityType, "permission": bit}, values: values{"all_fields": true}}
	}
	removed := func(entityType string, bit int, why string) want {
		w := has(entityType, bit)
		w.values, w.gone = nil, why
		return w
	}
	permission("vfolder", 1, has("vfolder", 1))
	permission("user", 2, has("user", 2))
	permission("project", 16, has("project", 16))
	for _, old := range []string{"keypair_resource_policy", "user_resource_policy"} {
		permission(old, 1, has("resource_policy", 1), has("storage_policy", 1), removed(old, 1, "0041 makes the three policy types resource_policy"))
	}
	// A metric has no permission type of its own: the READ of the session decides.
	permission("session", 1, has("session", 1), removed("session_metric", 1, "0087 deletes the metric types"))
	permission("audit_log", 1, removed("audit_log", 1, "0087 deletes the rows of a dangling field"))
	permission("error_log", 1, removed("error_log", 1, "0077 deletes the types that left the matrix"))
	permission("scope_admin", 1, removed("scope_admin", 1, "0078 keeps the bit UPDATE only"))

	assign := func(name string, user, n int) {
		rows = append(rows, row{
			name: name, table: "user_roles",
			values: values{"user_id": testID(userKind, user), "role_id": testID(roleKind, n), "granted_by": testID(userKind, 1)},
			want: []want{{
				table:  "role_user_relations",
				key:    values{"user_id": testID(userKind, user), "role_id": testID(roleKind, n)},
				values: values{"granted_by": testID(userKind, 1)},
			}},
		})
	}
	assign("assigned", 3, 1)
	assign("assigned to an inactive role", 3, 3)

	// 0078 gives the roles of the preset the type scope_admin.
	rows = append(rows, row{
		name: "admin role permission", table: "permissions",
		values: values{"role_id": testID(roleKind, 5), "entity_type": "user", "permission": 1},
		want:   []want{{table: "permissions", key: values{"role_id": testID(roleKind, 5), "entity_type": "scope_admin", "permission": 2}}},
	})

	// What 0079 makes of the admin users: the ready ones get the role of their domain, which is
	// made for a domain that has none.
	rows[0].want = append(rows[0].want, adminRole("domain-admin", 4, ref{table: "roles", column: "id", key: values{"id": testID(roleKind, 5)}}, false))
	otherRole := ref{table: "roles", column: "id", key: values{"role_preset_id": adminPreset, "scope_id": otherDomainID}}
	rows[0].want = append(rows[0].want,
		want{table: "roles", key: values{"role_preset_id": adminPreset, "scope_id": otherDomainID}, values: values{
			// A preset with no template names the role with its name and the start of the domain id.
			"name": "domain_admin-" + otherDomainID[:8], "state": "ready", "source": "system",
		}},
		adminRole("other-admin", 5, otherRole, false),
		adminRole("inactive-admin", 6, ref{table: "roles", column: "id", key: values{"id": testID(roleKind, 5)}}, false),
		adminRole("deleted-admin", 7, ref{table: "roles", column: "id", key: values{"id": testID(roleKind, 5)}}, true),
	)
	// The role 0079 makes has the permissions of the preset and is created in its domain.
	for _, p := range []struct {
		entityType string
		bit        int
	}{{"vfolder", 1}, {"vfolder", 2}, {"vfolder", 4}, {"scope_admin", 2}} {
		rows[0].want = append(rows[0].want, want{table: "permissions", key: values{"role_id": otherRole, "entity_type": p.entityType, "permission": p.bit}})
	}
	node := ref{table: "virtual_entities", column: "id", key: values{"entity_type": "role", "entity_id": otherRole}}
	rows[0].want = append(rows[0].want,
		want{table: "entity_memberships", key: values{"virtual_entity_id": node, "member_entity_id": node}},
		want{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": node}},
		want{table: "entity_memberships", key: values{"virtual_entity_id": nodeID(otherDomainID), "member_entity_id": node}},
		want{table: "scope_bindings", key: values{"virtual_entity_id": node, "scope_entity_id": nodeID(otherDomainID)}},
	)
	for _, n := range []int{1, 3} {
		rows = append(rows, entityRows("preset", "role_preset", testID(presetKind, n), globalID)...)
	}
	rows = append(rows, entityRows("deleted preset", "role_preset", testID(presetKind, 2), globalID)...)
	return area{name: "roles", rows: rows}
}

// adminRole is the relation of a user that was admin to the role of its domain, which a deleted
// user does not get.
func adminRole(name string, user int, role ref, deleted bool) want {
	w := want{table: "role_user_relations", key: values{"user_id": testID(userKind, user), "role_id": role}}
	if deleted {
		w.gone = "0079 gives no role to the deleted admin " + name
	}
	return w
}
