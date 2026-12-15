-- name: CreateResourceGroup :one
INSERT INTO resource_groups (name, description, is_active, is_public, is_default, use_host_network, scheduling_profile_id, session_profile_id, allowed_session_types)
VALUES (
    @name,
    sqlc.narg(description),
    COALESCE(sqlc.narg(is_active)::boolean, true),
    COALESCE(sqlc.narg(is_public)::boolean, true),
    COALESCE(sqlc.narg(is_default)::boolean, false),
    COALESCE(sqlc.narg(use_host_network)::boolean, false),
    COALESCE(sqlc.narg(scheduling_profile_id)::uuid, (SELECT sp.id FROM scheduling_profiles sp WHERE sp.is_default)),
    sqlc.narg(session_profile_id),
    COALESCE(sqlc.narg(allowed_session_types)::varchar[], ARRAY['interactive', 'batch', 'inference']::varchar[])
)
RETURNING id, name, description, is_active, is_public, is_default, use_host_network, scheduling_profile_id, session_profile_id, allowed_session_types, created_at, updated_at;

-- name: GetResourceGroup :one
SELECT id, name, description, is_active, is_public, is_default, use_host_network, scheduling_profile_id, session_profile_id, allowed_session_types, created_at, updated_at
FROM resource_groups
WHERE id = @id;

-- name: ExistingResourceGroups :many
SELECT id FROM resource_groups WHERE id = ANY(@ids::uuid[]);

-- name: LockResourceGroup :one
SELECT id, name, description, is_active, is_public, is_default, use_host_network, scheduling_profile_id, session_profile_id, allowed_session_types, created_at, updated_at
FROM resource_groups
WHERE id = @id
FOR UPDATE;

-- name: UpdateResourceGroup :one
UPDATE resource_groups
SET description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::varchar, description)
    END,
    is_active = COALESCE(sqlc.narg(is_active)::boolean, is_active),
    is_public = COALESCE(sqlc.narg(is_public)::boolean, is_public),
    is_default = COALESCE(sqlc.narg(is_default)::boolean, is_default),
    use_host_network = COALESCE(sqlc.narg(use_host_network)::boolean, use_host_network),
    scheduling_profile_id = COALESCE(sqlc.narg(scheduling_profile_id)::uuid, scheduling_profile_id),
    session_profile_id = CASE
        WHEN @clear_session_profile::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(session_profile_id)::uuid, session_profile_id)
    END,
    allowed_session_types = COALESCE(sqlc.narg(allowed_session_types)::varchar[], allowed_session_types),
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, is_active, is_public, is_default, use_host_network, scheduling_profile_id, session_profile_id, allowed_session_types, created_at, updated_at;

-- name: DeleteResourceGroup :execrows
DELETE FROM resource_groups
WHERE id = @id;

-- name: ResourceGroupInUse :one
SELECT EXISTS (SELECT 1 FROM agents x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM sessions x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM deployments x WHERE x.resource_group_id = @id)
    OR EXISTS (SELECT 1 FROM deployment_revisions x WHERE x.resource_group_id = @id);

-- name: ResourceGroupUsedBySessionTemplate :one
-- Remove the sqlc-vet-disable mark when session_templates(resource_group_id) has an index.
/* @sqlc-vet-disable */
SELECT EXISTS (SELECT 1 FROM session_templates WHERE resource_group_id = @id);

-- name: DefaultSchedulingProfileExists :one
SELECT EXISTS (SELECT 1 FROM scheduling_profiles WHERE is_default);

-- name: ListResourceGroupSlots :many
-- Capacity, used, free and the largest free of one agent count the alive agents that are schedulable.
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
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive')
GROUP BY a.resource_group_id, t.rank, t.slot_name
ORDER BY a.resource_group_id, t.rank, t.slot_name;
