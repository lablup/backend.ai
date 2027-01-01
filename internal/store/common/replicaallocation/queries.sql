-- name: LockReplica :one
-- The agent of the replica, locked until the commit so the records of one replica are written one
-- at a time.
SELECT agent_id FROM replicas WHERE id = @replica_id::uuid FOR NO KEY UPDATE;

-- name: LockAgent :exec
-- The agent a record adds to, locked until the commit. It conflicts with the shared lock of a
-- placement, so a placement that waited reads the committed used quantity.
SELECT id FROM agents WHERE id = @agent_id::uuid FOR NO KEY UPDATE;

-- name: LockReplicas :exec
-- The replicas a free takes, in the order of their ids: it waits for a record of one of them.
SELECT id FROM replicas WHERE id = ANY(@replica_ids::uuid[]) ORDER BY id FOR NO KEY UPDATE;

-- name: LockAgentResources :exec
-- The rows a free of the replicas changes, locked in the order of the agent and the slot.
SELECT r.id
FROM agent_resources r
WHERE (r.agent_id, r.resource_slot_type_id) IN (
    SELECT rp.agent_id, a.resource_slot_type_id
    FROM resource_allocations a
    JOIN replicas rp ON rp.id = a.replica_id
    WHERE a.replica_id = ANY(@replica_ids::uuid[]) AND a.freed_at IS NULL
)
ORDER BY r.agent_id, r.resource_slot_type_id
FOR NO KEY UPDATE;

-- name: RecordAllocations :one
-- Writes the allocation of each slot the replica has none of and adds it to the used quantity of
-- the agent, past its capacity if need be. An agent with no row of the slot gets one of capacity
-- 0, so a free takes off what was added. It returns the number of slots whose name is known.
WITH want AS (
    SELECT t.id AS resource_slot_type_id, s.quantity
    FROM (SELECT unnest(@slot_names::text[]) AS slot_name, unnest(@quantities::text[])::numeric AS quantity) s
    JOIN resource_slot_types t ON t.slot_name = s.slot_name
),
recorded AS (
    INSERT INTO resource_allocations (replica_id, resource_slot_type_id, requested, used, used_at)
    SELECT @replica_id::uuid, w.resource_slot_type_id, w.quantity, w.quantity, now()
    FROM want w
    ON CONFLICT (replica_id, resource_slot_type_id) DO NOTHING
    RETURNING resource_slot_type_id, used
),
added AS (
    INSERT INTO agent_resources AS r (agent_id, resource_slot_type_id, capacity, used)
    SELECT @agent_id::uuid, c.resource_slot_type_id, 0, c.used
    FROM recorded c
    ORDER BY c.resource_slot_type_id
    ON CONFLICT (agent_id, resource_slot_type_id) DO UPDATE
    SET used = r.used + EXCLUDED.used, updated_at = now()
)
SELECT count(*)::bigint FROM want;

-- name: RecordDevices :one
-- Writes the devices of the agent the replica has no record of. It returns the number of devices
-- that are of the agent.
WITH want AS (
    SELECT d.id AS agent_device_id, s.memory
    FROM (SELECT unnest(@agent_device_ids::uuid[]) AS id, unnest(@memories::text[])::numeric AS memory) s
    JOIN agent_devices d ON d.id = s.id AND d.agent_id = @agent_id::uuid
),
recorded AS (
    INSERT INTO kernel_devices (replica_id, agent_device_id, memory)
    SELECT @replica_id::uuid, w.agent_device_id, w.memory
    FROM want w
    ON CONFLICT (replica_id, agent_device_id) DO NOTHING
)
SELECT count(*)::bigint FROM want;

-- name: FreeAllocations :exec
-- Marks the allocations of the replicas freed and takes their used quantities off the agent of the
-- replica, once: a freed allocation is not freed again.
WITH freed AS (
    UPDATE resource_allocations a
    SET freed_at = now()
    FROM replicas rp
    WHERE a.replica_id = rp.id AND a.replica_id = ANY(@replica_ids::uuid[]) AND a.freed_at IS NULL
    RETURNING rp.agent_id, a.resource_slot_type_id, COALESCE(a.used, 0) AS used
)
UPDATE agent_resources r
SET used = r.used - t.used, updated_at = now()
FROM (
    SELECT f.agent_id, f.resource_slot_type_id, sum(f.used) AS used
    FROM freed f
    WHERE f.agent_id IS NOT NULL
    GROUP BY f.agent_id, f.resource_slot_type_id
) t
WHERE r.agent_id = t.agent_id AND r.resource_slot_type_id = t.resource_slot_type_id;
