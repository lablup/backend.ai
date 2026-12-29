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
				"name": "default", "is_default": true, "default_for_unspecified": "UNLIMITED",
				"total_resource_slots": values{"cpu": "4", "mem": "8g"}, "max_session_lifetime": 0,
				"max_concurrent_sessions": 5, "max_containers_per_session": 1, "idle_timeout": 3600,
				"allowed_vfolder_hosts": values{},
			},
			// With no user, the default keypair policy and the user policy named default make one policy.
			want: []want{{
				table: "resource_policies", key: values{"name": "default"},
				values: values{
					"is_user_default": true, "is_project_default": false, "default_for_unspecified": "UNLIMITED",
					"max_concurrent_sessions": 5, "max_containers_per_session": 1,
					"max_session_count_per_model_session": 10, "max_customized_image_count": 3,
				},
			}},
		},
		{
			name: "default user policy", table: "user_resource_policies",
			values: values{
				"name": "default", "max_vfolder_count": 0, "max_quota_scope_size": -1,
				"max_session_count_per_model_session": 10, "max_customized_image_count": 3,
			},
			// A limit of 0 or less is no limit.
			want: []want{{
				table: "storage_policies", key: values{"name": "default"},
				values: values{"is_user_default": true, "max_vfolder_count": nil, "max_quota_scope_size": nil},
			}},
		},
		{
			name: "default project policy", table: "project_resource_policies",
			values: values{"name": "default", "max_vfolder_count": 10, "max_quota_scope_size": 1 << 30, "max_network_count": 3},
			want: []want{
				{table: "resource_policies", key: values{"name": "project-default"}, values: values{"is_project_default": true, "max_network_count": 3}},
				{table: "storage_policies", key: values{"name": "project-default"}, values: values{"is_project_default": true, "max_vfolder_count": 10}},
			},
		},
		{
			name: "unused project policy", table: "project_resource_policies",
			values: values{"name": "unused", "max_vfolder_count": 1, "max_quota_scope_size": 0, "max_network_count": -1},
			want: []want{
				{table: "resource_policies", key: values{"name": "project-unused"}, gone: "0034 makes a policy of a project policy only when a project has it, or it is named default"},
				{table: "storage_policies", key: values{"name": "project-unused"}, values: values{"max_vfolder_count": 1, "max_quota_scope_size": nil}},
			},
		},
	}}
}
