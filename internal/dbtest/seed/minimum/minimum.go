// Package minimum holds the rows a database of a query test starts with: the ones the product
// cannot work without and a test cannot reasonably make. It imports no migration and no store, so
// the builder of a template can read it without either.
//
// A row is here when product code reads it by a flag or a name and fails without it. The default
// ingress gateway groups are here because many store tests read them as defaults. The slot cuda.mem
// is not, because only the GPU tests read it; neither are the metric presets and retention policies
// of the migrations. A test that reads a row that is not here makes it. The test of
// dbtest/templatedb checks that every row is one the migrations make.
package minimum

// SQL returns the statements that insert the rows into an empty database of the schema. A column
// left out takes its default, and the ids are fixed.
func SQL() string {
	return `
INSERT INTO global_entities (id, name) VALUES
	('01900000-0000-7000-8000-000000000001', 'global'),
	('01900000-0000-7000-8000-000000000002', 'public');

INSERT INTO permission_write_position (id, lsn) VALUES (true, '0/0');

-- The global values, which the product reads and cannot create.
INSERT INTO global_settings (id) VALUES (true);

INSERT INTO resource_policies (id, name, is_user_default, is_project_default, default_for_unspecified)
	VALUES ('01900000-0000-7000-8000-000000000003', 'default', true, true, 'UNLIMITED');
INSERT INTO storage_policies (id, name, is_user_default, is_project_default, permissions)
	VALUES ('01900000-0000-7000-8000-000000000004', 'default', true, true,
		'{create-vfolder,modify-vfolder,delete-vfolder,mount-in-session,upload-file,download-file,invite-others,set-user-specific-permission}');

-- The slots every session asks for, with the ids the migrations give them.
INSERT INTO resource_slot_types (id, slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon, rank, number_format_binary, number_format_round_length) VALUES
	('eff6619c-a85c-40f4-ae59-608b0f683b4f', 'cpu', 'count', true, true, 'CPU', 'CPU', 'Core', 'cpu', 100, false, 0),
	('9d1a589e-2a78-491e-97d0-32d2a0079564', 'mem', 'bytes', true, true, 'RAM', 'Memory', 'GiB', 'ram', 200, true, 0);

INSERT INTO app_config_definitions (id, name) VALUES
	('01900000-0000-7000-8000-000000000005', 'userConfig'),
	('01900000-0000-7000-8000-000000000006', 'domainConfig'),
	('01900000-0000-7000-8000-000000000007', 'publicConfigByDomain'),
	('01900000-0000-7000-8000-000000000008', 'publicConfig');
INSERT INTO app_config_allow_list (id, scope_type, rank, definition_id)
	VALUES ('01900000-0000-7000-8000-000000000009', 'public', 100, '01900000-0000-7000-8000-000000000008');

-- A resource group created with no scheduling profile takes the default one.
INSERT INTO scheduling_profiles (id, name, is_default, scheduler, scheduler_settings, agent_selector, agent_selector_settings, pending_timeout_seconds, allow_fractional_resource_fragmentation, default_tier, default_priority, default_is_preemptible, default_agent_selection_policy, handler_options, deployment_default_agent_selection_policy, deployment_default_deploying_timeout_seconds, deployment_route_cleanup_target_statuses, preemption_enabled, preemption_order, preemption_mode, preemption_min_runtime_seconds, preemption_victim_scope, fair_share_half_life_days, fair_share_lookback_days, fair_share_default_weight, cuda_share_unit_memory)
	VALUES ('01900000-0000-7000-8000-00000000000a', 'default', true, 'fifo', '{}', 'dispersed', '{}', 0, true, 10, 0, true, 'preferred', '{}', 'preferred', 7200, '{unhealthy}', false, 'oldest', 'terminate', 0, 'user', 7, 28, 1.0000, 2147483648);

-- A created domain, project and user take the default ingress gateway groups.
INSERT INTO ingress_gateway_groups (id, name, purpose, network, is_default) VALUES
	('01900000-0000-7000-8000-00000000000b', 'default-public', 'public', 'external', true),
	('01900000-0000-7000-8000-00000000000c', 'default-authenticated', 'authenticated', 'external', true);

-- The password login, which the product cannot create.
INSERT INTO auth_providers (id, slug, kind, name, rank, enabled, provisioning)
	VALUES ('01900000-0000-7000-8000-00000000000d', 'password', 'password', 'Password', 0, true, 'deny');

INSERT INTO virtual_entities (entity_type, entity_id)
	SELECT 'global', id FROM global_entities
	UNION ALL SELECT 'resource_policy', id FROM resource_policies
	UNION ALL SELECT 'storage_policy', id FROM storage_policies
	UNION ALL SELECT 'resource_slot_type', id FROM resource_slot_types
	UNION ALL SELECT 'app_config_definition', id FROM app_config_definitions
	UNION ALL SELECT 'app_config_allow_list', id FROM app_config_allow_list
	UNION ALL SELECT 'scheduling_profile', id FROM scheduling_profiles
	UNION ALL SELECT 'ingress_gateway_group', id FROM ingress_gateway_groups;

-- Each node is a member of itself and bound to itself. The nodes that are not global entities are
-- members of global and bound to it, and the slot types are shown to everyone through public.
INSERT INTO entity_memberships (virtual_entity_id, member_entity_id)
	SELECT id, id FROM virtual_entities
	UNION ALL
	SELECT g.id, v.id FROM virtual_entities g CROSS JOIN virtual_entities v
		WHERE g.entity_id = '01900000-0000-7000-8000-000000000001' AND v.entity_type <> 'global'
	UNION ALL
	SELECT p.id, v.id FROM virtual_entities p CROSS JOIN virtual_entities v
		WHERE p.entity_id = '01900000-0000-7000-8000-000000000002' AND v.entity_type = 'resource_slot_type';
INSERT INTO scope_bindings (virtual_entity_id, scope_entity_id)
	SELECT id, id FROM virtual_entities
	UNION ALL
	SELECT v.id, g.id FROM virtual_entities g CROSS JOIN virtual_entities v
		WHERE g.entity_id = '01900000-0000-7000-8000-000000000001' AND v.entity_type <> 'global'
	UNION ALL
	SELECT v.id, p.id FROM virtual_entities p CROSS JOIN virtual_entities v
		WHERE p.entity_id = '01900000-0000-7000-8000-000000000002' AND v.entity_type = 'resource_slot_type';
`
}
