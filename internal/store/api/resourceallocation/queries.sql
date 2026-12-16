-- name: ListAllocationsByID :many
SELECT a.id, a.kernel_id, t.slot_name,
    trim_scale(a.requested)::text AS requested,
    trim_scale(a.prereserved)::text AS prereserved,
    trim_scale(a.reserved)::text AS reserved,
    trim_scale(COALESCE(a.used, 0))::text AS used,
    (a.used IS NOT NULL)::boolean AS has_used,
    a.prereserved_at, a.reserved_at, a.used_at, a.freed_at, a.created_at
FROM resource_allocations a
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE a.id = ANY(@ids::uuid[]);

-- name: GetKernelSession :one
SELECT session_id FROM kernels WHERE id = @id;

-- name: SlotNamesByID :many
SELECT id, slot_name FROM resource_slot_types WHERE id = ANY(@ids::uuid[]);

-- name: KernelIDsOfSessions :many
SELECT id FROM kernels WHERE session_id = ANY(@session_ids::uuid[]);

-- name: KernelIDsOfUsers :many
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.user_id = ANY(@user_ids::uuid[]);

-- name: KernelIDsOfProjects :many
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.project_id = ANY(@project_ids::uuid[]);

-- name: KernelIDsOfDomains :many
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
WHERE p.domain_id = ANY(@domain_ids::uuid[]);

-- name: KernelIDsOfResourceGroups :many
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.resource_group_id = ANY(@group_ids::uuid[]);

-- name: ListSlotTypes :many
SELECT slot_name FROM resource_slot_types WHERE enabled ORDER BY rank, slot_name;

-- name: GetUserPolicy :one
SELECT resource_policy_id FROM users WHERE id = @id;

-- name: GetProjectPolicy :one
SELECT resource_policy_id, domain_id FROM projects WHERE id = @id;

-- name: GetDomainPolicy :one
SELECT resource_policy_id FROM domains WHERE id = @id;

-- name: GetPolicyDefault :one
SELECT default_for_unspecified FROM resource_policies WHERE id = @id;

-- name: ListPolicyLimits :many
SELECT t.slot_name, trim_scale(s.quantity)::text AS quantity
FROM resource_policy_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.resource_policy_id = @policy_id AND s.limit_type = 'total';

-- name: OccupiedByUser :many
SELECT t.slot_name, trim_scale(sum(coalesce(a.used, a.requested)))::text AS quantity
FROM resource_allocations a
JOIN kernels k ON k.id = a.kernel_id
JOIN sessions s ON s.id = k.session_id
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE a.freed_at IS NULL AND s.user_id = @user_id
GROUP BY t.slot_name;

-- name: OccupiedByProject :many
SELECT t.slot_name, trim_scale(sum(coalesce(a.used, a.requested)))::text AS quantity
FROM resource_allocations a
JOIN kernels k ON k.id = a.kernel_id
JOIN sessions s ON s.id = k.session_id
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE a.freed_at IS NULL AND s.project_id = @project_id
GROUP BY t.slot_name;

-- name: OccupiedByDomain :many
SELECT t.slot_name, trim_scale(sum(coalesce(a.used, a.requested)))::text AS quantity
FROM resource_allocations a
JOIN kernels k ON k.id = a.kernel_id
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE a.freed_at IS NULL AND p.domain_id = @domain_id
GROUP BY t.slot_name;

-- name: GroupUsage :many
-- Capacity, occupied, free and the largest free of one agent count the alive agents that are schedulable.
SELECT t.slot_name AS slot_name,
    COALESCE(sum(r.capacity), 0)::text AS capacity,
    COALESCE(sum(r.prereserved + r.reserved + r.used), 0)::text AS used,
    COALESCE(sum(r.capacity - r.prereserved - r.reserved - r.used), 0)::text AS free,
    COALESCE(max(r.capacity - r.prereserved - r.reserved - r.used), 0)::text AS max_per_node
FROM agents a
JOIN agent_resources r ON r.agent_id = a.id
JOIN resource_slot_types t ON t.id = r.resource_slot_type_id
WHERE a.resource_group_id = @group_id
    AND a.schedulable
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive')
GROUP BY t.rank, t.slot_name
ORDER BY t.rank, t.slot_name;

-- name: ListPresets :many
SELECT id, name, shared_memory, resource_group_id
FROM resource_presets
WHERE resource_group_id = @group_id OR resource_group_id IS NULL
ORDER BY name, id;

-- name: ListPresetSlots :many
SELECT s.resource_preset_id, t.slot_name, trim_scale(s.quantity)::text AS quantity
FROM resource_preset_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.resource_preset_id = ANY(@preset_ids::uuid[])
ORDER BY s.resource_preset_id, t.rank, t.slot_name;
