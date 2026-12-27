-- name: CreateResourceGroup :one
INSERT INTO resource_groups (name, description, is_active, is_public, is_default, use_host_network, network_driver, scheduling_profile_id, session_profile_id, allowed_session_types)
VALUES (
    @name,
    sqlc.narg(description),
    COALESCE(sqlc.narg(is_active)::boolean, true),
    COALESCE(sqlc.narg(is_public)::boolean, true),
    COALESCE(sqlc.narg(is_default)::boolean, false),
    COALESCE(sqlc.narg(use_host_network)::boolean, false),
    sqlc.narg(network_driver)::varchar,
    COALESCE(sqlc.narg(scheduling_profile_id)::uuid, (SELECT sp.id FROM scheduling_profiles sp WHERE sp.is_default)),
    sqlc.narg(session_profile_id),
    COALESCE(sqlc.narg(allowed_session_types)::varchar[], ARRAY['interactive', 'batch', 'inference']::varchar[])
)
RETURNING id, name, description, is_active, is_public, is_default, use_host_network, network_driver, scheduling_profile_id, session_profile_id, allowed_session_types, execution_environment_id,
    ARRAY(SELECT v.value FROM resource_group_node_label_values v WHERE v.resource_group_id = resource_groups.id ORDER BY v.position)::text[] AS node_label_values,
    created_at, updated_at;

-- name: GetResourceGroup :one
SELECT id, name, description, is_active, is_public, is_default, use_host_network, network_driver, scheduling_profile_id, session_profile_id, allowed_session_types, execution_environment_id,
    ARRAY(SELECT v.value FROM resource_group_node_label_values v WHERE v.resource_group_id = resource_groups.id ORDER BY v.position)::text[] AS node_label_values,
    created_at, updated_at
FROM resource_groups
WHERE id = @id;

-- name: ListResourceGroupsByID :many
SELECT id, name, description, is_active, is_public, is_default, use_host_network, network_driver, scheduling_profile_id, session_profile_id, allowed_session_types, execution_environment_id,
    ARRAY(SELECT v.value FROM resource_group_node_label_values v WHERE v.resource_group_id = resource_groups.id ORDER BY v.position)::text[] AS node_label_values,
    created_at, updated_at
FROM resource_groups
WHERE id = ANY(@ids::uuid[]);

-- name: GetResourceGroupCluster :one
SELECT execution_environment_id FROM resource_groups WHERE id = @id;

-- name: ResourceGroupHasAgents :one
SELECT EXISTS (SELECT 1 FROM agents WHERE resource_group_id = @id);

-- name: ListResourceGroupLabelValues :many
SELECT resource_group_id, value
FROM resource_group_node_label_values
WHERE resource_group_id = ANY(@ids::uuid[])
ORDER BY resource_group_id, position;

-- name: ExistingResourceGroups :many
SELECT id FROM resource_groups WHERE id = ANY(@ids::uuid[]);

-- name: LockResourceGroup :one
SELECT id, name, description, is_active, is_public, is_default, use_host_network, network_driver, scheduling_profile_id, session_profile_id, allowed_session_types, execution_environment_id,
    ARRAY(SELECT v.value FROM resource_group_node_label_values v WHERE v.resource_group_id = resource_groups.id ORDER BY v.position)::text[] AS node_label_values,
    created_at, updated_at
FROM resource_groups
WHERE id = @id
FOR UPDATE;

-- name: UpdateResourceGroup :execrows
UPDATE resource_groups
SET description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::varchar, description)
    END,
    is_active = COALESCE(sqlc.narg(is_active)::boolean, is_active),
    is_public = COALESCE(sqlc.narg(is_public)::boolean, is_public),
    is_default = COALESCE(sqlc.narg(is_default)::boolean, is_default),
    use_host_network = COALESCE(sqlc.narg(use_host_network)::boolean, use_host_network),
    network_driver = CASE
        WHEN @clear_network_driver::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(network_driver)::varchar, network_driver)
    END,
    scheduling_profile_id = COALESCE(sqlc.narg(scheduling_profile_id)::uuid, scheduling_profile_id),
    session_profile_id = CASE
        WHEN @clear_session_profile::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(session_profile_id)::uuid, session_profile_id)
    END,
    allowed_session_types = COALESCE(sqlc.narg(allowed_session_types)::varchar[], allowed_session_types),
    updated_at = now()
WHERE id = @id;

-- name: DeleteResourceGroup :execrows
DELETE FROM resource_groups
WHERE id = @id;

-- name: ResourceGroupInUse :one
SELECT EXISTS (SELECT 1 FROM agents x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM sessions x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM deployments x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM deployment_revisions x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM resource_groups g WHERE g.id = @id AND g.execution_environment_id IS NOT NULL);

-- name: ResourceGroupUsedBySessionTemplate :one
-- Remove the sqlc-vet-disable mark when session_templates(resource_group_id) has an index.
/* @sqlc-vet-disable */
SELECT EXISTS (SELECT 1 FROM session_templates WHERE resource_group_id = @id);

-- name: DefaultSchedulingProfileExists :one
SELECT EXISTS (SELECT 1 FROM scheduling_profiles WHERE is_default);

-- name: ListResourceGroupSlots :many
-- Capacity, used, free and the largest free of one agent count the alive agents that are schedulable and
-- have no node label value the group does not select.
SELECT a.resource_group_id AS resource_group_id,
    t.slot_name AS slot_name,
    COALESCE(sum(r.capacity), 0)::text AS capacity,
    COALESCE(sum(r.used), 0)::text AS used,
    (COALESCE(sum(r.capacity), 0) - COALESCE(sum(r.used), 0))::text AS free,
    COALESCE(max(r.capacity - r.used), 0)::text AS max_per_node
FROM agents a
JOIN agent_resources r ON r.agent_id = a.id
JOIN resource_slot_types t ON t.id = r.resource_slot_type_id
WHERE a.resource_group_id = ANY(@ids::uuid[])
    AND a.schedulable
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive')
GROUP BY a.resource_group_id, t.rank, t.slot_name
ORDER BY a.resource_group_id, t.rank, t.slot_name;

-- name: ListResourceGroupDeviceAgents :many
-- The agents whose devices count, the same agents as ListResourceGroupSlots: alive, schedulable
-- and with no node label value the group does not select.
SELECT a.resource_group_id AS resource_group_id, a.id AS agent_id
FROM agents a
WHERE a.resource_group_id = ANY(@ids::uuid[])
    AND a.schedulable
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive')
ORDER BY a.resource_group_id, a.id;

-- name: InsertDomainResourceGroupRelation :execrows
INSERT INTO domain_resource_group_relations (domain_id, resource_group_id)
VALUES (@domain_id, @resource_group_id)
ON CONFLICT DO NOTHING;

-- name: DeleteDomainResourceGroupRelation :execrows
DELETE FROM domain_resource_group_relations
WHERE domain_id = @domain_id AND resource_group_id = @resource_group_id;

-- name: DomainResourceGroupRelationExists :one
SELECT EXISTS (
    SELECT 1 FROM domain_resource_group_relations
    WHERE domain_id = @domain_id AND resource_group_id = @resource_group_id
);

-- name: GetDomainLifecycle :one
SELECT state, desired_state FROM domains WHERE id = @id FOR SHARE;

-- name: LockDomainLifecycle :one
SELECT state, desired_state FROM domains WHERE id = @id FOR NO KEY UPDATE;

-- name: ListDomainsOfResourceGroups :many
SELECT DISTINCT domain_id
FROM domain_resource_group_relations
WHERE resource_group_id = ANY(@resource_group_ids::uuid[])
  AND (cardinality(@included::uuid[]) = 0 OR domain_id = ANY(@included::uuid[]))
  AND NOT (domain_id = ANY(@excluded::uuid[]));

-- name: InsertProjectResourceGroupRelation :execrows
INSERT INTO project_resource_group_relations (project_id, resource_group_id)
VALUES (@project_id, @resource_group_id)
ON CONFLICT DO NOTHING;

-- name: DeleteProjectResourceGroupRelation :execrows
DELETE FROM project_resource_group_relations
WHERE project_id = @project_id AND resource_group_id = @resource_group_id;

-- name: ProjectResourceGroupRelationExists :one
SELECT EXISTS (
    SELECT 1 FROM project_resource_group_relations
    WHERE project_id = @project_id AND resource_group_id = @resource_group_id
);

-- name: GetProjectLifecycle :one
SELECT state, desired_state FROM projects WHERE id = @id FOR SHARE;

-- name: LockProjectLifecycle :one
SELECT state, desired_state FROM projects WHERE id = @id FOR NO KEY UPDATE;

-- name: ListProjectsOfResourceGroups :many
SELECT DISTINCT project_id
FROM project_resource_group_relations
WHERE resource_group_id = ANY(@resource_group_ids::uuid[])
  AND (cardinality(@included::uuid[]) = 0 OR project_id = ANY(@included::uuid[]))
  AND NOT (project_id = ANY(@excluded::uuid[]));

-- name: InsertUserResourceGroupRelation :execrows
INSERT INTO user_resource_group_relations (user_id, resource_group_id)
VALUES (@user_id, @resource_group_id)
ON CONFLICT DO NOTHING;

-- name: DeleteUserResourceGroupRelation :execrows
DELETE FROM user_resource_group_relations
WHERE user_id = @user_id AND resource_group_id = @resource_group_id;

-- name: UserResourceGroupRelationExists :one
SELECT EXISTS (
    SELECT 1 FROM user_resource_group_relations
    WHERE user_id = @user_id AND resource_group_id = @resource_group_id
);

-- name: GetUserLifecycle :one
SELECT state, desired_state FROM users WHERE id = @id FOR SHARE;

-- name: LockUserLifecycle :one
SELECT state, desired_state FROM users WHERE id = @id FOR NO KEY UPDATE;

-- name: ListUsersOfResourceGroups :many
SELECT DISTINCT user_id
FROM user_resource_group_relations
WHERE resource_group_id = ANY(@resource_group_ids::uuid[])
  AND (cardinality(@included::uuid[]) = 0 OR user_id = ANY(@included::uuid[]))
  AND NOT (user_id = ANY(@excluded::uuid[]));

-- name: InsertResourceGroupStorageVolumeRelation :execrows
INSERT INTO resource_group_storage_volume_relations (resource_group_id, storage_volume_id, is_default)
VALUES (@resource_group_id, @storage_volume_id, @is_default)
ON CONFLICT (resource_group_id, storage_volume_id) DO NOTHING;

-- name: DeleteResourceGroupStorageVolumeRelation :execrows
DELETE FROM resource_group_storage_volume_relations
WHERE resource_group_id = @resource_group_id AND storage_volume_id = @storage_volume_id;

-- name: GetResourceGroupStorageVolumeRelation :one
SELECT resource_group_id, storage_volume_id, enabled, is_default
FROM resource_group_storage_volume_relations
WHERE resource_group_id = @resource_group_id AND storage_volume_id = @storage_volume_id;

-- name: UpdateResourceGroupStorageVolumeRelation :one
UPDATE resource_group_storage_volume_relations
SET is_default = COALESCE(sqlc.narg(is_default)::boolean, is_default),
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled),
    updated_at = CASE WHEN sqlc.narg(is_default)::boolean IS NULL AND sqlc.narg(enabled)::boolean IS NULL THEN updated_at ELSE now() END
WHERE resource_group_id = @resource_group_id AND storage_volume_id = @storage_volume_id
RETURNING resource_group_id, storage_volume_id, enabled, is_default;

-- name: ExistingStorageVolumes :many
SELECT id FROM storage_volumes WHERE id = ANY(@ids::uuid[]);

-- name: ListStorageVolumesOfResourceGroups :many
SELECT DISTINCT storage_volume_id
FROM resource_group_storage_volume_relations
WHERE resource_group_id = ANY(@resource_group_ids::uuid[])
  AND (cardinality(@included::uuid[]) = 0 OR storage_volume_id = ANY(@included::uuid[]))
  AND NOT (storage_volume_id = ANY(@excluded::uuid[]));

-- name: ListSessionIDsOfScopedGroups :many
SELECT id FROM sessions WHERE resource_group_id IN (
  SELECT resource_group_id FROM domain_resource_group_relations WHERE domain_id = ANY(@domain_ids::uuid[])
  UNION
  SELECT resource_group_id FROM project_resource_group_relations WHERE project_id = ANY(@project_ids::uuid[])
  UNION
  SELECT resource_group_id FROM user_resource_group_relations WHERE user_id = ANY(@user_ids::uuid[])
);

-- name: ListDeploymentIDsOfScopedGroups :many
SELECT id FROM deployments WHERE resource_group_id IN (
  SELECT resource_group_id FROM domain_resource_group_relations WHERE domain_id = ANY(@domain_ids::uuid[])
  UNION
  SELECT resource_group_id FROM project_resource_group_relations WHERE project_id = ANY(@project_ids::uuid[])
  UNION
  SELECT resource_group_id FROM user_resource_group_relations WHERE user_id = ANY(@user_ids::uuid[])
);

-- name: ListDomainIDsOfScopedGroups :many
SELECT DISTINCT domain_id FROM domain_resource_group_relations WHERE resource_group_id IN (
  SELECT resource_group_id FROM domain_resource_group_relations WHERE domain_id = ANY(@domain_ids::uuid[])
  UNION
  SELECT resource_group_id FROM project_resource_group_relations WHERE project_id = ANY(@project_ids::uuid[])
  UNION
  SELECT resource_group_id FROM user_resource_group_relations WHERE user_id = ANY(@user_ids::uuid[])
);

-- name: ListProjectIDsOfScopedGroups :many
SELECT DISTINCT project_id FROM project_resource_group_relations WHERE resource_group_id IN (
  SELECT resource_group_id FROM domain_resource_group_relations WHERE domain_id = ANY(@domain_ids::uuid[])
  UNION
  SELECT resource_group_id FROM project_resource_group_relations WHERE project_id = ANY(@project_ids::uuid[])
  UNION
  SELECT resource_group_id FROM user_resource_group_relations WHERE user_id = ANY(@user_ids::uuid[])
);

-- name: ListUserIDsOfScopedGroups :many
SELECT DISTINCT user_id FROM user_resource_group_relations WHERE resource_group_id IN (
  SELECT resource_group_id FROM domain_resource_group_relations WHERE domain_id = ANY(@domain_ids::uuid[])
  UNION
  SELECT resource_group_id FROM project_resource_group_relations WHERE project_id = ANY(@project_ids::uuid[])
  UNION
  SELECT resource_group_id FROM user_resource_group_relations WHERE user_id = ANY(@user_ids::uuid[])
);

-- name: ExistingResourcePolicies :many
SELECT id FROM resource_policies WHERE id = ANY(@ids::uuid[]);

-- name: ExistingSessionProfiles :many
SELECT id FROM session_profiles WHERE id = ANY(@ids::uuid[]);

-- name: DeleteDomainResourceGroupAssignments :exec
DELETE FROM domain_resource_group_assignments WHERE domain_id = @domain_id;

-- name: InsertDomainResourceGroupAssignment :one
INSERT INTO domain_resource_group_assignments (domain_id, resource_group_id, resource_policy_id, session_profile_id)
VALUES (@domain_id, @resource_group_id, sqlc.narg(resource_policy_id), sqlc.narg(session_profile_id))
RETURNING domain_id, resource_group_id, resource_policy_id, session_profile_id, created_at, updated_at;

-- name: DeleteProjectResourceGroupAssignments :exec
DELETE FROM project_resource_group_assignments WHERE project_id = @project_id;

-- name: InsertProjectResourceGroupAssignment :one
INSERT INTO project_resource_group_assignments (project_id, resource_group_id, resource_policy_id, session_profile_id)
VALUES (@project_id, @resource_group_id, sqlc.narg(resource_policy_id), sqlc.narg(session_profile_id))
RETURNING project_id, resource_group_id, resource_policy_id, session_profile_id, created_at, updated_at;

-- name: DeleteUserResourceGroupAssignments :exec
DELETE FROM user_resource_group_assignments WHERE user_id = @user_id;

-- name: InsertUserResourceGroupAssignment :one
INSERT INTO user_resource_group_assignments (user_id, resource_group_id, resource_policy_id, session_profile_id)
VALUES (@user_id, @resource_group_id, sqlc.narg(resource_policy_id), sqlc.narg(session_profile_id))
RETURNING user_id, resource_group_id, resource_policy_id, session_profile_id, created_at, updated_at;
