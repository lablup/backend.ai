-- name: MarkLostAgents :many
WITH stale AS (
    SELECT id FROM runtime_objects
    WHERE target_type = 'agent' AND observed_state = ANY(@live_states::text[]) AND observed_at < @before::timestamptz
    ORDER BY observed_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
), lost AS (
    UPDATE runtime_objects ro
    SET observed_state = 'lost'
    FROM stale
    WHERE ro.id = stale.id
    RETURNING ro.id, ro.target_id, ro.observed_at, ro.observed
), recorded AS (
    INSERT INTO runtime_observations (runtime_object_id, target_type, target_id, observed_state, observed_at, observed)
    SELECT id, 'agent', target_id, 'lost', observed_at, observed FROM lost
)
SELECT target_id FROM lost;

-- name: GetAgentByName :one
SELECT id, name, resource_group_id, schedulable, first_contact_at, region, addr, public_host, architecture, version,
    compute_plugins, created_at, updated_at
FROM agents
WHERE name = @name;

-- name: ResourceGroupIDByName :one
SELECT id FROM resource_groups WHERE name = @name;

-- name: DefaultResourceGroupID :one
SELECT id FROM resource_groups WHERE is_default LIMIT 1;

-- name: InsertAgent :one
INSERT INTO agents (name, resource_group_id, first_contact_at, region, addr, public_host, architecture, version, compute_plugins)
VALUES (@name, @resource_group_id, @first_contact_at, @region, @addr, @public_host, @architecture, @version, @compute_plugins)
ON CONFLICT (name) DO NOTHING
RETURNING id;

-- name: UpdateAgentFromReport :exec
UPDATE agents
SET region = @region, addr = @addr, public_host = @public_host, architecture = @architecture, version = @version,
    compute_plugins = @compute_plugins, updated_at = now()
WHERE id = @id;

-- name: UpsertAgentCapacities :execrows
INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity, device_count, device_memory, device_shareable)
SELECT @agent_id::uuid, rst.id, c.capacity, c.device_count, c.device_memory, c.device_shareable
FROM jsonb_to_recordset(@slots::jsonb) AS c(slot_name text, capacity numeric, device_count integer, device_memory numeric, device_shareable integer)
JOIN resource_slot_types rst ON rst.slot_name = c.slot_name
ON CONFLICT (agent_id, resource_slot_type_id) DO UPDATE
SET capacity = EXCLUDED.capacity, device_count = EXCLUDED.device_count, device_memory = EXCLUDED.device_memory, device_shareable = EXCLUDED.device_shareable, updated_at = now();

-- name: DeleteVacantAgentResources :exec
DELETE FROM agent_resources ar
USING resource_slot_types rst
WHERE ar.agent_id = @agent_id AND rst.id = ar.resource_slot_type_id
    AND rst.slot_name <> ALL(@slot_names::text[])
    AND ar.prereserved = 0 AND ar.reserved = 0 AND ar.used = 0;

-- name: UnknownSlotNames :many
SELECT n::text AS name FROM unnest(@names::text[]) AS n
WHERE NOT EXISTS (SELECT 1 FROM resource_slot_types rst WHERE rst.slot_name = n);

-- name: FindImageIDs :many
SELECT id, name, architecture
FROM images
WHERE name = ANY(@names::text[]) AND architecture = ANY(@architectures::text[]);

-- name: UpsertAgentImages :exec
INSERT INTO agent_image_relations (agent_id, image_id, observed_at)
SELECT @agent_id::uuid, i, @observed_at::timestamptz FROM unnest(@image_ids::uuid[]) AS i
ON CONFLICT (agent_id, image_id) DO UPDATE SET observed_at = EXCLUDED.observed_at
WHERE agent_image_relations.observed_at < EXCLUDED.observed_at;

-- name: DeleteOtherAgentImages :exec
DELETE FROM agent_image_relations
WHERE agent_id = @agent_id AND observed_at < @observed_at AND image_id <> ALL(@image_ids::uuid[]);

-- name: DeleteAgentImages :exec
DELETE FROM agent_image_relations
WHERE agent_id = @agent_id AND observed_at < @observed_at AND image_id = ANY(@image_ids::uuid[]);

-- name: ListPendingImagePurges :many
SELECT id, agent_id, force, no_prune, (now() - created_at) > @expiry::interval AS expired
FROM agent_image_purges
WHERE status = 'pending'
ORDER BY created_at, id
LIMIT @batch_size;

-- name: ListImagePurgeImages :many
SELECT purge_id, image_id, name
FROM agent_image_purge_images
WHERE purge_id = ANY(@purge_ids::uuid[])
ORDER BY purge_id, ordinal;

-- name: FinishImagePurge :execrows
UPDATE agent_image_purges
SET status = @status, error_message = sqlc.narg(error_message), updated_at = now()
WHERE id = @id AND status = 'pending';

-- name: SetImagePurgeImageErrors :exec
UPDATE agent_image_purge_images i
SET error = t.error
FROM jsonb_to_recordset(@errors::jsonb) AS t(ordinal int, error text)
WHERE i.purge_id = @purge_id AND i.ordinal = t.ordinal AND t.error <> '';

-- name: LockEnvironmentLease :one
-- The row of the lease when this holder holds it with this term and it has not expired. The
-- shared lock keeps the lease from being acquired by another holder until the write commits.
SELECT term FROM leases
WHERE name = @name AND holder = @holder AND term = @term AND expires_at > now()
FOR SHARE;

-- name: SetAgentEnvironment :exec
UPDATE agents
SET execution_environment_id = @environment_id, node_label_value = sqlc.narg(node_label_value)
WHERE id = @id
    AND (execution_environment_id IS DISTINCT FROM @environment_id OR node_label_value IS DISTINCT FROM sqlc.narg(node_label_value));

-- name: EnvironmentHasNodeLabels :one
-- The key share lock holds off a delete of the environment. A report takes it before the lock of the
-- resource group, the order in which the API server locks them.
SELECT (node_label_key IS NOT NULL)::boolean AS labeled
FROM execution_environments
WHERE id = @id
FOR KEY SHARE;

-- name: NodeLabelGroup :one
-- The resource group that selects the value in the environment, locked until the commit. The lock
-- conflicts with a change of the group, and after a wait a group that left the environment is not
-- returned.
SELECT g.id
FROM resource_group_node_label_values v
JOIN resource_groups g ON g.id = v.resource_group_id AND g.execution_environment_id = v.execution_environment_id
WHERE v.execution_environment_id = @environment_id AND v.value = @value
FOR SHARE OF g;

-- name: ClusterGroup :one
-- The resource group when it still belongs to the environment, locked as NodeLabelGroup locks it.
SELECT id
FROM resource_groups
WHERE id = @id AND execution_environment_id = @environment_id
FOR SHARE;

-- name: MoveAgentToGroup :exec
UPDATE agents
SET resource_group_id = @resource_group_id, updated_at = now()
WHERE id = @id;

-- name: AgentRunsUnfinishedSession :one
-- Whether an unfinished session runs a kernel on the agent, as SessionsHoldingAgent of the API
-- server store reads it. A session that only designates the agent does not count.
SELECT EXISTS (
    SELECT 1
    FROM kernels k
    JOIN sessions s ON s.id = k.session_id
    WHERE k.agent_id = @agent_id AND k.is_current AND k.state NOT IN ('terminated', 'cancelled')
        AND s.state NOT IN ('terminated', 'cancelled')
);

-- name: EnvironmentNodeName :one
-- The name of the agent of the environment, with the name of the environment.
SELECT a.name AS agent_name, e.name AS environment_name
FROM agents a
JOIN execution_environments e ON e.id = a.execution_environment_id
WHERE a.id = @id AND e.id = @environment_id;

-- name: EnvironmentAgentID :one
-- The agent that stands for the node of the environment, named `<environment>_<node>`.
SELECT a.id
FROM agents a
JOIN execution_environments e ON e.id = a.execution_environment_id
WHERE e.id = @environment_id AND a.name = e.name || '_' || @node::text;
