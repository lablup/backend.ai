-- name: ListAgentDevices :many
-- The devices of the agents that are not gone. The nil id is a device with no model name.
SELECT d.agent_id, d.id, COALESCE(d.device_model_id, '00000000-0000-0000-0000-000000000000')::uuid AS model_id, d.memory::text AS memory, d.shareable
FROM agent_devices d
WHERE d.agent_id = ANY(@agent_ids::uuid[]) AND d.gone_at IS NULL
ORDER BY d.agent_id, d.id;

-- name: ListAgentDeviceHolds :many
-- The kernels of the agents that reserved or use cuda.mem and did not free it, as
-- agent_free_cuda_devices counts them, with one row for each device a kernel got, gone ones
-- included, and one row for a kernel with none. A missing value is the nil id or ''.
SELECT k.agent_id, k.id AS kernel_id, g.cuda_devices,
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
ORDER BY k.agent_id, k.id, kd.id;
