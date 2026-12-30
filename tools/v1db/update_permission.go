package main

import "slices"

// The roles, role preset and entity shares of v1 that allow UPDATE on a session or a deployment.
// The tables are those of the role and vfolder areas; the values are made up in the shapes of
// 26.10.3. 0114 moves the shares of a model deployment to `deployment`, and they keep their
// permissions. 0139 gives `ingress` to them and shares the ingress of a deployment shared with
// UPDATE. No row gets the bit 32, the removed USE.

const (
	updateShareKind = 0x20
	updateEdgeKind  = 0x21
)

func updatePermissionArea() area {
	rows := []row{}
	custom, admin, preset := testID(roleKind, 1), testID(roleKind, 5), testID(presetKind, 1)
	noUse := "no migration adds the removed USE"
	update := func(table, owner, id, entityType string) {
		key := values{owner: id, "entity_type": entityType, "permission": 2}
		unused := want{table: table, key: values{owner: id, "entity_type": entityType, "permission": 32}, gone: noUse}
		rows = append(rows, row{
			name: table + " " + id + " update of " + entityType, table: table, values: key,
			want: []want{{table: table, key: key}, unused},
		})
	}
	update("permissions", "role_id", custom, "session")
	update("permissions", "role_id", custom, "deployment")
	update("permissions", "role_id", admin, "session")
	update("permissions", "role_id", admin, "deployment")
	update("role_permission_presets", "role_preset_id", preset, "session")
	update("role_permission_presets", "role_preset_id", preset, "deployment")

	session, deployment := sessionTestID(1), dpID(dpDeploymentKind, dpReady)
	share := func(n int, targetType, target string, s values) {
		id := testID(updateShareKind, n)
		v := values{"id": id, "target_entity_type": targetType, "target_entity_id": target, "permission_cap": 3}
		for k, x := range s {
			v[k] = x
		}
		rows = append(rows, entityRows("update share "+id, "entity_share", id, target)...)
		rows = append(rows, row{
			name: "update share of " + targetType, table: "entity_shares", values: v,
			want: []want{{table: "entity_shares", key: values{"id": id}, values: values{"target_entity_type": targetType, "permission_cap": 3}}},
		})
	}
	// 0139: READ and UPDATE for the hand-made role, every operation for the default preset and its
	// role. The expectations join the row of the UPDATE on `deployment`, so no row is added.
	ingress := func(table, owner, id string, bits ...int) {
		name := table + " " + id + " update of deployment"
		n := slices.IndexFunc(rows, func(r row) bool { return r.name == name })
		for _, bit := range bits {
			rows[n].want = append(rows[n].want, want{table: table, key: values{owner: id, "entity_type": "ingress", "permission": bit}})
		}
	}
	ingress("permissions", "role_id", custom, 1, 2)
	ingress("permissions", "role_id", admin, 1, 2, 4, 8, 16)
	ingress("role_permission_presets", "role_preset_id", preset, 1, 2, 4, 8, 16)

	// The model deployment of the issue: shared with UPDATE, decided by `deployment` after 0114.
	share(1, "deployment", deployment, values{"status": "pending", "recipient_email": "update@example.com"})
	rows[len(rows)-1].want = append(rows[len(rows)-1].want, want{
		table: "entity_shares", key: values{"recipient_email": "update@example.com", "target_entity_type": "ingress"},
		values: values{"permission_cap": 3, "status": "pending"},
	})
	share(2, "session", session, values{"status": "accepted", "recipient_entity_type": "project", "recipient_entity_id": vfMemberProject})

	edge := testID(updateEdgeKind, 1)
	rows = append(rows, row{
		name: "lent session", table: "entity_memberships",
		values: values{"id": edge, "virtual_entity_id": nodeID(vfMemberProject), "member_entity_id": nodeID(session), "capped": true},
		want:   []want{{table: "entity_memberships", key: values{"id": edge}, values: values{"capped": true}}},
	})
	for _, bit := range []int{1, 2} {
		key := values{"membership_id": edge, "permission": bit}
		rows = append(rows, row{name: "lent session bit", table: "entity_membership_caps", values: key,
			want: []want{{table: "entity_membership_caps", key: key}}})
	}
	rows[len(rows)-1].want = append(rows[len(rows)-1].want,
		want{table: "entity_membership_caps", key: values{"membership_id": edge, "permission": 32}, gone: noUse})
	return area{name: "update permission", rows: rows}
}
