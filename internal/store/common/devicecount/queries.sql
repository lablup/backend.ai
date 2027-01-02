-- name: ListAgentDevices :many
-- The devices of the agents that are not gone. The nil id is a device with no model name.
SELECT d.agent_id, d.id, COALESCE(d.device_model_id, '00000000-0000-0000-0000-000000000000')::uuid AS model_id, d.memory::text AS memory, d.shareable
FROM agent_devices d
WHERE d.agent_id = ANY(@agent_ids::uuid[]) AND d.gone_at IS NULL
ORDER BY d.agent_id, d.id;

-- name: ListAgentDeviceHolds :many
-- The kernels and replicas of the agents that reserved or use cuda.mem and did not free it, with
-- one row for each device one got, gone ones included, and one row for one with none. The whole
-- devices of a replica are those it got all the memory of. A missing value is the nil id or ''.
SELECT k.agent_id, k.id::uuid AS subject_id, g.cuda_devices,
    (al.reserved + COALESCE(al.used, 0))::text AS memory,
    COALESCE(k.device_model_id, '00000000-0000-0000-0000-000000000000')::uuid AS model_id,
    COALESCE(k.device_memory::text, '')::text AS device_memory,
    COALESCE(kd.agent_device_id, '00000000-0000-0000-0000-000000000000')::uuid AS received_device_id,
    COALESCE(kd.memory::text, '')::text AS received_memory
FROM kernels k
JOIN resource_allocations al ON al.kernel_id = k.id AND al.freed_at IS NULL AND (al.reserved > 0 OR COALESCE(al.used, 0) > 0)
JOIN resource_slot_types t ON t.id = al.resource_slot_type_id AND t.slot_name = 'cuda.mem'
JOIN kernel_groups g ON g.id = k.kernel_group_id
LEFT JOIN kernel_devices kd ON kd.kernel_id = k.id
WHERE k.agent_id = ANY(@agent_ids::uuid[])
UNION ALL
SELECT r.agent_id, r.id, (count(kd.id) FILTER (WHERE kd.memory >= d.memory) OVER (PARTITION BY r.id))::integer,
    (al.reserved + COALESCE(al.used, 0))::text,
    '00000000-0000-0000-0000-000000000000'::uuid,
    ''::text,
    COALESCE(kd.agent_device_id, '00000000-0000-0000-0000-000000000000')::uuid,
    COALESCE(kd.memory::text, '')::text
FROM replicas r
JOIN resource_allocations al ON al.replica_id = r.id AND al.freed_at IS NULL AND (al.reserved > 0 OR COALESCE(al.used, 0) > 0)
JOIN resource_slot_types t ON t.id = al.resource_slot_type_id AND t.slot_name = 'cuda.mem'
LEFT JOIN kernel_devices kd ON kd.replica_id = r.id
LEFT JOIN agent_devices d ON d.id = kd.agent_device_id
WHERE r.agent_id = ANY(@agent_ids::uuid[])
ORDER BY agent_id, subject_id, received_device_id;
