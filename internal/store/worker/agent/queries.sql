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

-- name: LockResourceGroupCluster :one
-- The execution environment of the group, which FOR SHARE keeps from changing until the commit.
SELECT execution_environment_id FROM resource_groups WHERE id = @id FOR SHARE;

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
INSERT INTO agent_resources (agent_id, resource_slot_type_id, capacity)
SELECT @agent_id::uuid, rst.id, c.capacity
FROM jsonb_to_recordset(@slots::jsonb) AS c(slot_name text, capacity numeric)
JOIN resource_slot_types rst ON rst.slot_name = c.slot_name
ON CONFLICT (agent_id, resource_slot_type_id) DO UPDATE
SET capacity = EXCLUDED.capacity, updated_at = now();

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

-- name: AgentRunsUnfinishedWork :one
-- Whether an unfinished session runs a kernel on the agent, or a replica without a session
-- that has not ended runs on it, as the move of the API server store reads them. A session that
-- only designates the agent does not count.
SELECT (EXISTS (
    SELECT 1
    FROM kernels k
    JOIN sessions s ON s.id = k.session_id
    WHERE k.agent_id = @agent_id AND k.is_current AND k.state NOT IN ('terminated', 'cancelled')
        AND s.state NOT IN ('terminated', 'cancelled')
) OR EXISTS (
    SELECT 1
    FROM replicas r
    WHERE r.agent_id = @agent_id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'
))::boolean AS busy;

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

-- name: ReportDeviceModels :many
-- What a device report needs of the device models. A row with a model_name is a combination of
-- the devices that has no device model, in the order they are locked; an empty generation is
-- none. A row with a device_model_id is a device model that a row the report writes (the rows of
-- UpdateAgentDevices, MarkGoneAgentDevices and InsertAgentDevices) has before or after it. A
-- report that changes no device gets no such row.
WITH written AS (
    SELECT d.device_model_id AS before, n.device_model_id AS after
    FROM agent_devices d
    JOIN jsonb_to_recordset(@devices::jsonb) AS r(device_uuid text, driver text, pool text, device_name text,
            model_name text, memory numeric, shareable boolean, attributes jsonb)
        ON d.device_uuid = r.device_uuid OR (d.device_uuid IS NULL AND r.device_uuid IS NULL
            AND d.driver = r.driver AND d.pool = r.pool AND d.device_name = r.device_name)
    LEFT JOIN device_model_names n ON n.driver = r.driver AND n.model_name = r.model_name AND n.memory = r.memory
    WHERE d.agent_id = @agent_id::uuid
        AND (d.device_model_id, d.driver, d.pool, d.device_name, d.memory, d.shareable, d.attributes, d.gone_at)
            IS DISTINCT FROM (n.device_model_id, r.driver, r.pool, r.device_name, r.memory, r.shareable, r.attributes, NULL::timestamptz)
    UNION ALL
    SELECT d.device_model_id, NULL
    FROM agent_devices d
    WHERE d.agent_id = @agent_id::uuid AND d.gone_at IS NULL
        AND NOT EXISTS (
            SELECT 1 FROM jsonb_to_recordset(@devices::jsonb) AS g(device_uuid text, driver text, pool text, device_name text)
            WHERE d.device_uuid = g.device_uuid OR (d.device_uuid IS NULL AND g.device_uuid IS NULL
                AND d.driver = g.driver AND d.pool = g.pool AND d.device_name = g.device_name))
        AND NOT EXISTS (
            SELECT 1 FROM jsonb_to_recordset(@unknown_pools::jsonb) AS p(driver text, pool text)
            WHERE p.driver = d.driver AND p.pool = d.pool)
    UNION ALL
    SELECT NULL, n.device_model_id
    FROM jsonb_to_recordset(@devices::jsonb) AS a(device_uuid text, driver text, pool text, device_name text,
            model_name text, memory numeric)
    JOIN device_model_names n ON n.driver = a.driver AND n.model_name = a.model_name AND n.memory = a.memory
    WHERE NOT EXISTS (
        SELECT 1 FROM agent_devices d
        WHERE d.agent_id = @agent_id::uuid AND (d.device_uuid = a.device_uuid OR (d.device_uuid IS NULL AND a.device_uuid IS NULL
            AND d.driver = a.driver AND d.pool = a.pool AND d.device_name = a.device_name)))
)
SELECT m.driver::text AS driver, m.model_name::text AS model_name, m.memory::text AS memory,
    coalesce(max(m.generation), '')::text AS generation, '00000000-0000-0000-0000-000000000000'::uuid AS device_model_id
FROM jsonb_to_recordset(@devices::jsonb) AS m(driver text, model_name text, generation text, memory numeric)
WHERE m.model_name IS NOT NULL AND NOT EXISTS (
    SELECT 1 FROM device_model_names x WHERE x.driver = m.driver AND x.model_name = m.model_name AND x.memory = m.memory)
GROUP BY m.driver, m.model_name, m.memory
UNION ALL
SELECT DISTINCT '', '', '', '', v.id::uuid
FROM written CROSS JOIN LATERAL (VALUES (written.before), (written.after)) AS v(id)
WHERE v.id IS NOT NULL
ORDER BY 1, 2, 3;

-- name: LockDeviceModelName :exec
SELECT pg_advisory_xact_lock(hashtextextended('device_model_name:' || @key::text, 0));

-- name: PublicScopeID :one
SELECT id FROM global_entities WHERE name = 'public';

-- name: InsertDeviceModel :one
INSERT INTO device_models (display_name, generation, memory)
VALUES (@display_name, NULLIF(sqlc.arg(generation)::text, ''), (sqlc.arg(memory)::text)::numeric)
RETURNING id;

-- name: InsertDeviceModelName :exec
INSERT INTO device_model_names (driver, model_name, memory, device_model_id)
VALUES (@driver, @model_name, (sqlc.arg(memory)::text)::numeric, @device_model_id);

-- name: UpdateAgentDevices :exec
-- A device is found by its UUID, and one without a UUID by its location. Only a row that differs
-- is written.
UPDATE agent_devices d
SET device_model_id = n.device_model_id, driver = r.driver, pool = r.pool, device_name = r.device_name,
    memory = r.memory, shareable = r.shareable, attributes = r.attributes, gone_at = NULL, updated_at = now()
FROM jsonb_to_recordset(@devices::jsonb) AS r(device_uuid text, driver text, pool text, device_name text,
        model_name text, memory numeric, shareable boolean, attributes jsonb)
    LEFT JOIN device_model_names n ON n.driver = r.driver AND n.model_name = r.model_name AND n.memory = r.memory
WHERE d.agent_id = @agent_id
    AND (d.device_uuid = r.device_uuid OR (d.device_uuid IS NULL AND r.device_uuid IS NULL
        AND d.driver = r.driver AND d.pool = r.pool AND d.device_name = r.device_name))
    AND (d.device_model_id, d.driver, d.pool, d.device_name, d.memory, d.shareable, d.attributes, d.gone_at)
        IS DISTINCT FROM (n.device_model_id, r.driver, r.pool, r.device_name, r.memory, r.shareable, r.attributes, NULL::timestamptz);

-- name: MarkGoneAgentDevices :exec
UPDATE agent_devices d
SET gone_at = now(), updated_at = now()
WHERE d.agent_id = @agent_id AND d.gone_at IS NULL
    AND NOT EXISTS (
        SELECT 1 FROM jsonb_to_recordset(@devices::jsonb) AS r(device_uuid text, driver text, pool text, device_name text)
        WHERE d.device_uuid = r.device_uuid OR (d.device_uuid IS NULL AND r.device_uuid IS NULL
            AND d.driver = r.driver AND d.pool = r.pool AND d.device_name = r.device_name))
    AND NOT EXISTS (
        SELECT 1 FROM jsonb_to_recordset(@unknown_pools::jsonb) AS p(driver text, pool text)
        WHERE p.driver = d.driver AND p.pool = d.pool);

-- name: InsertAgentDevices :exec
INSERT INTO agent_devices (agent_id, device_model_id, device_uuid, driver, pool, device_name, memory, shareable, attributes)
SELECT @agent_id::uuid, n.device_model_id, r.device_uuid, r.driver, r.pool, r.device_name, r.memory, r.shareable, r.attributes
FROM jsonb_to_recordset(@devices::jsonb) AS r(device_uuid text, driver text, pool text, device_name text,
        model_name text, memory numeric, shareable boolean, attributes jsonb)
    LEFT JOIN device_model_names n ON n.driver = r.driver AND n.model_name = r.model_name AND n.memory = r.memory
WHERE NOT EXISTS (
    SELECT 1 FROM agent_devices d
    WHERE d.agent_id = @agent_id::uuid AND (d.device_uuid = r.device_uuid OR (d.device_uuid IS NULL AND r.device_uuid IS NULL
        AND d.driver = r.driver AND d.pool = r.pool AND d.device_name = r.device_name)));

-- name: LockGoneAgentDevices :many
SELECT d.id
FROM agent_devices d
WHERE d.gone_at < now() - @retention::interval
    AND NOT EXISTS (SELECT 1 FROM kernel_devices k WHERE k.agent_device_id = d.id)
ORDER BY d.gone_at, d.id
LIMIT @batch_size
FOR UPDATE SKIP LOCKED;

-- name: DeleteUnusedAgentDevices :execrows
DELETE FROM agent_devices d
WHERE d.id = ANY(@ids::uuid[]) AND NOT EXISTS (SELECT 1 FROM kernel_devices k WHERE k.agent_device_id = d.id);

-- name: FillableKernelDeviceModels :many
-- The unended kernels that got a device of the agent, have no device model and can have one: all
-- their devices have one model and memory. It reads from the devices of the agent; the agent id
-- of a kernel may be that of an earlier agent.
WITH held AS (
    SELECT DISTINCT kd.kernel_id
    FROM agent_devices d
    JOIN kernel_devices kd ON kd.agent_device_id = d.id
    JOIN kernels k ON k.id = kd.kernel_id
    WHERE d.agent_id = @agent_id AND k.device_model_id IS NULL AND k.state NOT IN ('terminated', 'cancelled')
)
SELECT h.kernel_id::uuid AS kernel_id, (array_agg(d.device_model_id))[1]::uuid AS device_model_id
FROM held h
JOIN kernel_devices kd ON kd.kernel_id = h.kernel_id
JOIN agent_devices d ON d.id = kd.agent_device_id
GROUP BY h.kernel_id
HAVING count(DISTINCT d.memory) = 1 AND count(DISTINCT d.device_model_id) = 1 AND count(d.device_model_id) = count(*);

-- name: LockDeviceModels :many
-- In the order of their ids, as a merge locks its two.
SELECT id::uuid AS id FROM device_models WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockFillKernels :many
-- A kernel another transaction holds is left to the next report, so the fill waits for none. FOR
-- UPDATE also skips a kernel an observation is recording the devices of.
SELECT id FROM kernels WHERE id = ANY(@ids::uuid[]) FOR UPDATE SKIP LOCKED;

-- name: FillKernelDeviceModels :exec
-- Reads the devices again after the kernels are locked. Only a locked device model is written.
WITH got AS (
    SELECT kd.kernel_id, (array_agg(d.device_model_id))[1]::uuid AS device_model_id, min(d.memory)::numeric AS memory
    FROM kernel_devices kd
    JOIN agent_devices d ON d.id = kd.agent_device_id
    WHERE kd.kernel_id = ANY(@kernel_ids::uuid[])
    GROUP BY kd.kernel_id
    HAVING count(DISTINCT d.memory) = 1 AND count(DISTINCT d.device_model_id) = 1
        AND count(d.device_model_id) = count(*)
)
UPDATE kernels k
SET device_model_id = got.device_model_id, device_memory = got.memory, updated_at = now()
FROM got
WHERE k.id = got.kernel_id AND k.device_model_id IS NULL AND k.state NOT IN ('terminated', 'cancelled')
    AND got.device_model_id = ANY(@model_ids::uuid[]);
