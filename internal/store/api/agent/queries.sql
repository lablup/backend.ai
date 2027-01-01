-- name: GetAgent :one
SELECT id, name, resource_group_id, schedulable, first_contact_at, region, addr, public_host, architecture, version,
    compute_plugins, created_at, updated_at
FROM agents
WHERE id = @id;

-- name: LockAgent :one
SELECT id, name, resource_group_id, schedulable, first_contact_at, region, addr, public_host, architecture, version,
    compute_plugins, created_at, updated_at
FROM agents
WHERE id = @id
FOR UPDATE;

-- name: LockAgentRuntimeObject :exec
SELECT target_id FROM runtime_objects WHERE target_type = 'agent' AND target_id = @id FOR UPDATE;

-- name: UpdateAgentSchedulable :one
UPDATE agents
SET schedulable = COALESCE(sqlc.narg(schedulable)::boolean, schedulable), updated_at = now()
WHERE id = @id
RETURNING id, name, resource_group_id, schedulable, first_contact_at, region, addr, public_host, architecture, version,
    compute_plugins, created_at, updated_at;

-- name: AgentPlacement :one
SELECT execution_environment_id, node_label_value FROM agents WHERE id = @id;

-- name: LockResourceGroupCluster :one
-- The lock of a move into the group. It conflicts with a change of the cluster of the group,
-- which holds until the commit. A move takes it before the lock of the agent, the order of a
-- node report.
SELECT execution_environment_id FROM resource_groups WHERE id = @id FOR SHARE;

-- name: MoveAgent :one
UPDATE agents
SET resource_group_id = @resource_group_id, updated_at = now()
WHERE id = @id
RETURNING id, name, resource_group_id, schedulable, first_contact_at, region, addr, public_host, architecture, version,
    compute_plugins, created_at, updated_at;

-- name: DeleteAgent :execrows
DELETE FROM agents WHERE id = @id;

-- name: ListAgentStatuses :many
SELECT target_id, observed_state
FROM runtime_objects
WHERE target_type = 'agent' AND target_id = ANY(@ids::uuid[]);

-- name: ListAgentResources :many
SELECT ar.id, ar.agent_id, rst.slot_name,
    trim_scale(ar.capacity)::text AS capacity,
    trim_scale(ar.prereserved)::text AS prereserved,
    trim_scale(ar.reserved)::text AS reserved,
    trim_scale(ar.used)::text AS used,
    trim_scale(ar.capacity - ar.prereserved - ar.reserved - ar.used)::text AS free,
    ar.created_at, ar.updated_at
FROM agent_resources ar
JOIN resource_slot_types rst ON rst.id = ar.resource_slot_type_id
WHERE ar.agent_id = ANY(@agent_ids::uuid[])
ORDER BY ar.agent_id, rst.rank, rst.slot_name;

-- name: ListImageAgentIDs :many
SELECT agent_id
FROM agent_image_relations
WHERE image_id = @image_id;

-- name: ResourceGroupsOfDomains :many
SELECT DISTINCT resource_group_id FROM domain_resource_group_relations WHERE domain_id = ANY(@ids::uuid[]);

-- name: ResourceGroupsOfProjects :many
SELECT DISTINCT resource_group_id FROM project_resource_group_relations WHERE project_id = ANY(@ids::uuid[]);

-- name: ResourceGroupsOfUsers :many
SELECT DISTINCT resource_group_id FROM user_resource_group_relations WHERE user_id = ANY(@ids::uuid[]);

-- name: ExistingResourceGroups :many
SELECT id FROM resource_groups WHERE id = ANY(@ids::uuid[]);

-- name: ImageNames :many
SELECT id, name FROM images WHERE id = ANY(@ids::uuid[]);

-- name: InsertAgentImagePurge :one
INSERT INTO agent_image_purges (agent_id, force, no_prune)
VALUES (@agent_id, @force, @no_prune)
RETURNING id;

-- name: InsertAgentImagePurgeImages :exec
INSERT INTO agent_image_purge_images (purge_id, ordinal, image_id, name)
SELECT @purge_id::uuid, t.ordinal, t.image_id, t.name
FROM jsonb_to_recordset(@images::jsonb) AS t(ordinal int, image_id uuid, name text);

-- name: CountKernelsOfAgent :one
SELECT count(*) FROM kernels WHERE agent_id = @agent_id;

-- name: CountReplicasOfAgent :one
-- The replicas that refer to the agent, ended ones included: those placed on it and those with
-- a record of one of its devices.
SELECT count(*) FROM (
    SELECT r.id FROM replicas r WHERE r.agent_id = @agent_id
    UNION
    SELECT kd.replica_id
    FROM agent_devices d
    JOIN kernel_devices kd ON kd.agent_device_id = d.id
    WHERE d.agent_id = @agent_id AND kd.replica_id IS NOT NULL
) x;

-- name: DeploymentsRunningReplicasOnAgent :many
-- The deployments with a replica without a session that has not ended on the agent.
SELECT d.id
FROM deployments d
WHERE d.id IN (SELECT r.deployment_id FROM replicas r WHERE r.agent_id = @agent_id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated')
ORDER BY d.id;

-- name: SessionsHoldingAgent :many
SELECT s.id
FROM sessions s
WHERE s.state NOT IN ('terminated', 'cancelled')
    AND s.id IN (SELECT k.session_id FROM kernels k WHERE k.agent_id = @agent_id AND k.is_current AND k.state NOT IN ('terminated', 'cancelled'))
UNION
SELECT s.id
FROM session_agent_relations r
JOIN sessions s ON s.id = r.session_id
WHERE r.agent_id = @agent_id AND s.resource_group_id <> @resource_group_id AND s.state NOT IN ('terminated', 'cancelled')
ORDER BY id;

-- name: DeploymentsDesignatingAgent :many
SELECT d.id
FROM agent_deployment_relations r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.agent_id = @agent_id AND d.resource_group_id <> @resource_group_id AND d.state <> 'terminated'
ORDER BY d.id;

-- name: RequestSessionsTerminated :many
WITH old AS (
    SELECT id, desired_state FROM sessions
    WHERE id = ANY(@ids::uuid[]) AND state NOT IN ('terminated', 'cancelled')
    FOR UPDATE
)
UPDATE sessions s
SET desired_state = 'terminated', updated_at = now()
FROM old
WHERE s.id = old.id
RETURNING s.id, old.desired_state AS previous;

-- name: DeleteSessionDesignations :exec
DELETE FROM session_agent_relations WHERE agent_id = @agent_id AND session_id = ANY(@session_ids::uuid[]);

-- name: DeleteDeploymentDesignations :exec
DELETE FROM agent_deployment_relations WHERE agent_id = @agent_id AND deployment_id = ANY(@deployment_ids::uuid[]);

-- name: AgentIDsInGroups :many
SELECT a.id
FROM agents a
WHERE a.resource_group_id = ANY(@group_ids::uuid[])
    AND (sqlc.narg(schedulable)::boolean IS NULL OR a.schedulable = sqlc.narg(schedulable)::boolean)
    AND (cardinality(@statuses::text[]) = 0 OR EXISTS (
        SELECT 1 FROM runtime_objects ro
        WHERE ro.target_type = 'agent' AND ro.target_id = a.id AND ro.observed_state = ANY(@statuses::text[])));

-- name: AgentIDsByStatus :many
SELECT a.id
FROM runtime_objects ro
JOIN agents a ON a.id = ro.target_id
WHERE ro.target_type = 'agent' AND ro.observed_state = ANY(@statuses::text[])
    AND (sqlc.narg(schedulable)::boolean IS NULL OR a.schedulable = sqlc.narg(schedulable)::boolean);

-- name: SlotTypeIDsByName :many
SELECT id FROM resource_slot_types WHERE slot_name = ANY(@names::text[]);

-- name: SlotNamesByID :many
SELECT id, slot_name FROM resource_slot_types WHERE id = ANY(@ids::uuid[]);

-- name: ListResourcesByID :many
SELECT ar.id, ar.agent_id, rst.slot_name,
    trim_scale(ar.capacity)::text AS capacity,
    trim_scale(ar.prereserved)::text AS prereserved,
    trim_scale(ar.reserved)::text AS reserved,
    trim_scale(ar.used)::text AS used,
    trim_scale(ar.capacity - ar.prereserved - ar.reserved - ar.used)::text AS free,
    ar.created_at, ar.updated_at
FROM agent_resources ar
JOIN resource_slot_types rst ON rst.id = ar.resource_slot_type_id
WHERE ar.id = ANY(@ids::uuid[]);

-- name: ListSessionsByID :many
SELECT id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id
FROM sessions
WHERE id = ANY(@ids::uuid[]);

-- name: SessionIDsOnResourceGroups :many
SELECT DISTINCT k.session_id
FROM kernels k
JOIN agents a ON a.id = k.agent_id
WHERE a.resource_group_id = ANY(@resource_group_ids::uuid[]) AND (k.is_current OR NOT @current_only::boolean);

-- name: ListDevicesByID :many
SELECT id, agent_id, device_model_id, device_uuid, driver, pool, device_name, trim_scale(memory)::text AS memory,
    shareable, attributes, gone_at, created_at, updated_at
FROM agent_devices
WHERE id = ANY(@ids::uuid[]);
