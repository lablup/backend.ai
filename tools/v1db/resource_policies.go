package main

// The slot types and the three kinds of resource policy of v1. The values and their ranges are
// from 26.10.3: src/ai/backend/manager/models/resource_policy/row.py (columns) and
// fixtures/manager/example-{resource-slot-types,keypairs,users}.json (the default policies).
// 0034 makes resource_policies and 0035 makes storage_policies from them.
func resourcePolicyArea() area {
	return area{name: "resource_policies", rows: []row{
		{
			name: "slot type cpu", table: "resource_slot_types",
			values: values{"slot_name": "cpu", "slot_type": "count", "required": true},
			want:   []want{{table: "resource_slot_types", key: values{"slot_name": "cpu"}, values: values{"slot_type": "count"}}},
		},
		{
			name: "slot type mem", table: "resource_slot_types",
			values: values{"slot_name": "mem", "slot_type": "bytes", "required": true},
			want:   []want{{table: "resource_slot_types", key: values{"slot_name": "mem"}, values: values{"slot_type": "bytes"}}},
		},
		{
			name: "default keypair policy", table: "keypair_resource_policies",
			values: values{
				"uuid": testID(policyKind, 1),
				"name": "default", "is_default": true, "default_for_unspecified": "UNLIMITED",
				"total_resource_slots": values{"cpu": "4", "mem": "8g"}, "max_session_lifetime": 0,
				"max_concurrent_sessions": 5, "max_containers_per_session": 1, "idle_timeout": 3600,
				"allowed_vfolder_hosts": values{},
			},
			// With no user, the default keypair policy and the user policy named default make one policy.
			want: []want{
				{
					table: "resource_policies", key: values{"name": "default"},
					values: values{
						"is_user_default": true, "is_project_default": false, "default_for_unspecified": "UNLIMITED",
						"has_pending_resource_limit": false, "max_concurrent_sessions": 5, "max_containers_per_session": 1,
						"max_session_count_per_model_session": 10, "max_customized_image_count": 3,
					},
				},
				// 0019 makes the idle timeout a checker, bound to the users of the default keypairs and
				// left disabled: main applied it only with a server setting on.
				{table: "idle_checkers", key: values{"name": "migrated-network-timeout-3600"}, values: values{
					"type": "network_timeout", "settings": values{"max_network_inactivity_seconds": 3600},
				}},
				{table: "idle_checker_bindings", key: values{
					"scope_type": "user", "scope_id": testID(userKind, 3),
					"idle_checker_id": ref{table: "idle_checkers", column: "id", key: values{"name": "migrated-network-timeout-3600"}},
				}, values: values{"enabled": false}},
				totalSlot(defaultPolicy(), "cpu", 4),
				totalSlot(defaultPolicy(), "mem", 8<<30),
			},
		},
		{
			name: "default user policy", table: "user_resource_policies",
			values: values{
				"uuid": testID(policyKind, 2),
				"name": "default", "max_vfolder_count": 0, "max_quota_scope_size": -1,
				"max_session_count_per_model_session": 10, "max_customized_image_count": 3,
			},
			// A limit of 0 or less is no limit.
			want: []want{{
				table: "storage_policies", key: values{"name": "default"},
				values: values{"is_user_default": true, "max_vfolder_count": nil, "max_quota_scope_size": nil},
			}},
		},
		// The limits of 0 and below, and the slots of 0 and of no limit.
		{
			// A network limit below 0 is no limit, in the policy a project takes too.
			name: "unbounded network project policy", table: "project_resource_policies",
			values: values{"uuid": testID(policyKind, 6), "name": "unbounded-network", "max_vfolder_count": 1, "max_quota_scope_size": 1, "max_network_count": -1},
			want:   []want{{table: "resource_policies", key: values{"name": "project-unbounded-network"}, values: values{"max_network_count": nil}}},
		},
		limitPolicy("zero", 7, 0, values{"cpu": "0", "mem": "Infinity"}),
		limitPolicy("negative", 8, -1, values{}),
		userPolicy("zero", 9, 0),
		userPolicy("negative", 10, -1),
		{
			// A project with slots takes a policy of its own.
			name: "bounded project policy", table: "project_resource_policies",
			values: values{
				"uuid": testID(policyKind, 5), "name": "bounded", "max_vfolder_count": -1, "max_quota_scope_size": -1, "max_network_count": 0},
			want: []want{
				{table: "resource_policies", key: values{"name": "project-bounded"}, values: values{"max_network_count": 0, "is_project_default": false}},
				{table: "storage_policies", key: values{"name": "project-bounded"}, values: values{"max_vfolder_count": nil, "max_quota_scope_size": nil}},
				totalSlot(ref{table: "resource_policies", column: "id", key: values{"name": "project-bounded"}}, "cpu", 2),
			},
		},
		{
			name: "default project policy", table: "project_resource_policies",
			values: values{
				"uuid": testID(policyKind, 3), "name": "default", "max_vfolder_count": 10, "max_quota_scope_size": 1 << 30, "max_network_count": 3},
			want: []want{
				{table: "resource_policies", key: values{"name": "project-default"}, values: values{"is_project_default": true, "max_network_count": 3}},
				{table: "storage_policies", key: values{"name": "project-default"}, values: values{"is_project_default": true, "max_vfolder_count": 10}},
			},
		},
		{
			name: "unused project policy", table: "project_resource_policies",
			values: values{
				"uuid": testID(policyKind, 4), "name": "unused", "max_vfolder_count": 1, "max_quota_scope_size": 0, "max_network_count": -1},
			want: []want{
				{table: "resource_policies", key: values{"name": "project-unused"}, gone: "0034 makes a policy of a project policy only when a project has it, or it is named default"},
				{table: "storage_policies", key: values{"name": "project-unused"}, values: values{"max_vfolder_count": 1, "max_quota_scope_size": nil}},
			},
		},
	}}
}

// defaultPolicy is the id of the resource policy the default keypair policy becomes.
func defaultPolicy() ref {
	return ref{table: "resource_policies", column: "id", key: values{"name": "default"}}
}

// totalSlot is the total quantity of a slot of the resource policy policy.
func totalSlot(policy ref, slot string, quantity int) want {
	return want{
		table: "resource_policy_slots",
		key: values{
			"resource_policy_id":    policy,
			"resource_slot_type_id": ref{table: "resource_slot_types", column: "id", key: values{"slot_name": slot}},
			"limit_type":            "total",
		},
		values: values{"quantity": quantity},
	}
}

// limitPolicy is a keypair policy with every limit at n. A session limit of 0 or less is no limit.
func limitPolicy(name string, id, n int, slots values) row {
	policy := ref{table: "resource_policies", column: "id", key: values{"name": name}}
	r := row{
		name: name + " keypair policy", table: "keypair_resource_policies",
		values: values{
			"uuid": testID(policyKind, id), "name": name, "default_for_unspecified": "LIMITED", "total_resource_slots": slots,
			"max_concurrent_sessions": n, "max_concurrent_sftp_sessions": n, "max_containers_per_session": n,
			"max_pending_session_count": n, "max_priority": 0, "idle_timeout": 0, "allowed_vfolder_hosts": values{},
		},
		want: []want{{table: "resource_policies", key: values{"name": name}, values: values{
			"default_for_unspecified": "LIMITED", "is_user_default": false, "max_concurrent_sessions": nil,
			"max_concurrent_sftp_sessions": nil, "max_containers_per_session": nil, "max_pending_session_count": nil,
			"max_tier": 0,
		}}},
	}
	if _, ok := slots["cpu"]; ok {
		unlimited := totalSlot(policy, "mem", 0)
		unlimited.values = values{"quantity": nil}
		r.want = append(r.want, totalSlot(policy, "cpu", 0), unlimited)
	}
	return r
}

// userPolicy is a user policy with every limit at n. A folder limit of 0 or less is no limit, and
// the other limits of 0 or less allow none.
func userPolicy(name string, id, n int) row {
	return row{
		name: name + " user policy", table: "user_resource_policies",
		values: values{
			"uuid": testID(policyKind, id), "name": name, "max_vfolder_count": n, "max_quota_scope_size": n, "max_session_count_per_model_session": n,
			"max_customized_image_count": n, "max_concurrent_logins": n,
		},
		want: []want{
			{table: "storage_policies", key: values{"name": name}, values: values{"max_vfolder_count": nil, "max_quota_scope_size": nil}},
			{table: "resource_policies", key: values{"name": name}, values: values{
				"max_session_count_per_model_session": 0, "max_customized_image_count": 0, "max_concurrent_logins": 0,
			}},
		},
	}
}
