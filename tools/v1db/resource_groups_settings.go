package main

import "strings"

// The settings of a resource group that are not the defaults and the relations of a resource group.
// The values are from 26.10.3: models/resource_group/types.py (ResourceGroupOpts),
// common/schema/resource_group.py (PreemptionConfig), data/session/options.py
// (DefaultSessionOptions), data/deployment/types.py (DeploymentOptions),
// data/resource_group/types.py (FairShareResourceGroupSpec) and common/types.py (MountInfoEntry).
// preemption.preemptible_priority and fair_share_spec.decay_unit_days have no column after 0036, so
// they are left out of the expectation.
// repositories/ops/v2/relation/write.py (create_relations) makes the graph rows of a relation: the
// scope governs the resource group under READ, and the resource group holds READ of the scope.

const (
	seedRegistryID = "33500000-0000-7000-8013-000000000001"
	seedImageID    = "33500000-0000-7000-8013-000000000002"
)

// groupOptions is the four option columns of a resource group.
type groupOptions struct{ scheduler, session, deployment, fairShare values }

// settingsOptions is the options of s-lifo, with no setting left at its default.
func settingsOptions() groupOptions {
	opts := values{
		"allowed_session_types": []any{"batch"}, "agent_selection_strategy": "concentrated",
		"agent_selector_config": values{"made_up": 1}, "config": values{"num_retries_to_skip": 3}, "pending_timeout": 600.0,
		"allow_fractional_resource_fragmentation": false, "route_cleanup_target_statuses": []any{"unhealthy", "degraded"},
		"preemption": values{
			"enabled": true, "preemptible_priority": 7, "order": "newest", "mode": "reschedule",
			"preemption_min_runtime": 60.0, "victim_scope": "project",
		},
	}
	session := values{
		"priority": 20, "job_priority": 5, "is_preemptible": false, "cluster_mode": "multi-node",
		"default_failure_policy": "tolerant", "agent_selection_policy": "strict",
		"interpolation": values{"delimiters": []any{values{"start": "{{", "end": "}}"}}},
		"handler_options": values{
			"default": values{"timeout": 100, "max_retry_count": 2},
			"by_handler": values{
				"schedule-sessions": values{"timeout": 10, "max_retry_count": nil},
				"sweep-sessions":    values{"timeout": 20, "max_retry_count": 1},
			},
		},
		"default_kernel_execution_spec": values{
			"resource_input": values{
				"image_id": seedImageID, "resources": []any{values{"resource_type": "cpu", "quantity": "2"}},
				"resource_opts": values{"shmem": 134217728},
			},
			"environ": values{"LANG": "C"}, "startup_command": "python main.py", "bootstrap_script": "echo 부트",
			"batch_timeout_sec": 60, "starts_at": nil,
			"mounts": []any{values{
				"vfolder_id": seedFolderID, "mount_destination": "/home/work/data", "subpath": "sub", "mount_perm": "ro",
			}},
		},
	}
	deployment := values{
		"agent_selection_policy": "strict",
		"handler_options":        values{"default": values{"timeout": 900}, "by_handler": values{}},
	}
	fairShare := values{
		"half_life_days": 3, "lookback_days": 14, "decay_unit_days": 1, "default_weight": "2.5",
		"resource_weights": values{"cpu": "2"},
	}
	return groupOptions{scheduler: opts, session: session, deployment: deployment, fairShare: fairShare}
}

// settingsWants is what the settings of s-lifo become: a scheduling profile and a session profile.
func settingsWants() []want {
	scheduling := ref{table: "scheduling_profiles", column: "id", key: values{"name": "s-lifo"}}
	session := ref{table: "session_profiles", column: "id", key: values{"name": "s-lifo"}}
	return []want{
		{table: "resource_groups", key: values{"id": groupTestID(2)}, values: values{
			"scheduling_profile_id": scheduling, "session_profile_id": session,
		}},
		{table: "scheduling_profiles", key: values{"name": "s-lifo"}, values: values{
			"scheduler_settings": values{"num_retries_to_skip": 3}, "agent_selector_settings": values{"made_up": 1},
			"pending_timeout_seconds": 600, "allow_fractional_resource_fragmentation": false,
			"default_tier": 20, "default_priority": 5, "default_is_preemptible": false, "default_agent_selection_policy": "strict",
			"handler_options": values{
				"default":    values{"timeout": 100, "max_retry_count": 2},
				"by_handler": values{"schedule": values{"timeout": 10, "max_retry_count": nil}},
			},
			"deployment_default_agent_selection_policy": "strict", "deployment_default_deploying_timeout_seconds": 900,
			"deployment_route_cleanup_target_statuses": []string{"degraded", "unhealthy"},
			"preemption_enabled":                       true, "preemption_order": "newest", "preemption_mode": "reschedule",
			"preemption_min_runtime_seconds": 60, "preemption_victim_scope": "project",
			"fair_share_half_life_days": 3, "fair_share_lookback_days": 14, "fair_share_default_weight": 2.5,
		}},
		{table: "scheduling_profile_fair_share_weights", key: values{"scheduling_profile_id": scheduling, "resource_slot_type_id": slotType("cpu")},
			values: values{"weight": 2}},
		{table: "session_profiles", key: values{"name": "s-lifo"}, values: values{
			"cluster_mode": "multi-node", "interpolation_delimiters": []any{values{"start": "{{", "end": "}}"}},
			"kernel_image_id": seedImageID, "kernel_shared_memory": 134217728, "kernel_environ": values{"LANG": "C"},
			"kernel_startup_command": "python main.py", "kernel_bootstrap_script": "echo 부트", "kernel_batch_timeout_seconds": 60,
		}},
		{table: "session_profile_kernel_slots", key: values{"session_profile_id": session, "resource_slot_type_id": slotType("cpu")},
			values: values{"quantity": 2}},
		{table: "session_profile_mounts", key: values{"session_profile_id": session, "vfolder_id": seedFolderID},
			values: values{"mount_destination": "/home/work/data", "subpath": "sub", "mount_permission": "ro"}},
	}
}

// defaultImageRows is the registry and the image of the default kernel. 0029 makes the registry a
// namespace.
func defaultImageRows() []row {
	rows := []row{plainRow("s-registry", "container_registries", values{
		"id": seedRegistryID, "url": "https://cr.example.com", "registry_name": "cr.example.com", "type": "docker", "project": "s",
	}, want{table: "container_registry_namespaces", key: values{"id": seedRegistryID}})}
	node := entityRows("s-registry", "container_registry", seedRegistryID, globalID)
	node[0].want[0].key = values{"entity_type": "container_registry_namespace", "entity_id": seedRegistryID}
	rows = append(rows, node...)
	rows = append(rows, plainRow("s-image", "images", values{
		"id": seedImageID, "name": "cr.example.com/s/python:3.13", "project": "s", "image": "python", "tag": "3.13",
		"registry": "cr.example.com", "registry_id": seedRegistryID, "architecture": "x86_64",
		"config_digest": "sha256:" + strings.Repeat("b", 64), "size_bytes": 1 << 30, "type": "COMPUTE",
		"labels": values{}, "resources": values{},
	}, want{table: "images", key: values{"id": seedImageID}, values: values{"name": "cr.example.com/s/python:3.13"}}))
	return append(rows, entityRows("s-image", "image", seedImageID, seedRegistryID)...)
}

// relationGraphRows is the graph rows of the n-th relation of the resource group s-fifo with the
// scope of scopeID.
func relationGraphRows(n int, scopeID string) []row {
	group, scope := nodeID(groupTestID(1)), nodeID(scopeID)
	id := presetTestID(0x100 + n)
	binding := values{"virtual_entity_id": group, "scope_entity_id": scope}
	share := values{"virtual_entity_id": group, "member_entity_id": scope}
	label := "relation " + scopeID
	return []row{
		{
			name: label + " govern", table: "scope_bindings",
			values: values{"virtual_entity_id": group, "scope_entity_id": scope, "permission_cap": 1},
			want:   []want{{table: "scope_bindings", key: binding, values: values{"permission_cap": 1}}},
		},
		{
			name: label + " share", table: "entity_memberships",
			values: values{"id": id, "virtual_entity_id": group, "member_entity_id": scope, "capped": true},
			want:   []want{{table: "entity_memberships", key: share, values: values{"id": id, "capped": true}}},
		},
		{
			name: label + " cap", table: "entity_membership_caps",
			values: values{"membership_id": id, "permission": 1, "all_fields": true},
			want:   []want{{table: "entity_membership_caps", key: values{"membership_id": id, "permission": 1}, values: values{"all_fields": true}}},
		},
	}
}
