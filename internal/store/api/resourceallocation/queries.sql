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

-- name: KernelIDsInScope :many
-- The kernels of the sessions of a scope: the sessions, users, projects or domains that are
-- set, and the resource groups. An unset argument leaves its condition out.
-- The scope arguments are optional, so the plan does not choose an index of the sessions.
/* @sqlc-vet-disable */
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
WHERE (sqlc.narg(session_ids)::uuid[] IS NULL OR s.id = ANY(sqlc.narg(session_ids)::uuid[]))
    AND (sqlc.narg(user_ids)::uuid[] IS NULL OR s.user_id = ANY(sqlc.narg(user_ids)::uuid[]))
    AND (sqlc.narg(project_ids)::uuid[] IS NULL OR s.project_id = ANY(sqlc.narg(project_ids)::uuid[]))
    AND (sqlc.narg(domain_ids)::uuid[] IS NULL OR p.domain_id = ANY(sqlc.narg(domain_ids)::uuid[]))
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR s.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: ListSlotTypes :many
SELECT slot_name FROM resource_slot_types WHERE enabled ORDER BY rank, slot_name;

-- name: GetProjectDomain :one
SELECT domain_id FROM projects WHERE id = @id;

-- name: GetResourceGroupUsable :one
-- Whether the project, its domain or the user is assigned the resource group, or the group is public.
SELECT (g.is_public
    OR EXISTS (SELECT 1 FROM project_resource_group_relations pr WHERE pr.project_id = @project_id AND pr.resource_group_id = g.id)
    OR EXISTS (SELECT 1 FROM domain_resource_group_relations dr WHERE dr.domain_id = @domain_id AND dr.resource_group_id = g.id)
    OR EXISTS (SELECT 1 FROM user_resource_group_relations ur WHERE ur.user_id = @user_id AND ur.resource_group_id = g.id)
)::bool AS usable
FROM resource_groups g
WHERE g.id = @id;

-- name: ListApplicablePolicies :many
-- The resource policies of the user, the project and the domain: the one of each scope (every
-- resource group together) and the one of its assignment to the resource group, as the
-- scheduler reads them.
SELECT 'user'::text AS scope, false AS per_group, u.resource_policy_id AS policy_id
FROM users u
WHERE u.id = @user_id AND u.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'user', true, a.resource_policy_id
FROM user_resource_group_assignments a
WHERE a.user_id = @user_id AND a.resource_group_id = @group_id AND a.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'project', false, p.resource_policy_id
FROM projects p
WHERE p.id = @project_id AND p.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'project', true, a.resource_policy_id
FROM project_resource_group_assignments a
WHERE a.project_id = @project_id AND a.resource_group_id = @group_id AND a.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'domain', false, d.resource_policy_id
FROM domains d
WHERE d.id = @domain_id AND d.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'domain', true, a.resource_policy_id
FROM domain_resource_group_assignments a
WHERE a.domain_id = @domain_id AND a.resource_group_id = @group_id AND a.resource_policy_id IS NOT NULL;

-- name: GetPolicyDefault :one
SELECT default_for_unspecified FROM resource_policies WHERE id = @id;

-- name: ListPolicyLimits :many
-- A NULL quantity of the policy is no limit.
SELECT t.slot_name, trim_scale(COALESCE(s.quantity, 0))::text AS quantity, (s.quantity IS NOT NULL)::boolean AS limited
FROM resource_policy_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.resource_policy_id = @policy_id AND s.limit_type = 'total';

-- name: OccupiedBy :many
-- The quantity the sessions of a scope occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
-- Each argument that is set limits the sessions to a user, a project, a domain or a resource group.
-- The scope arguments are optional, so the plan does not choose an index of the sessions.
/* @sqlc-vet-disable */
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN projects p ON p.id = s.project_id
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[])
    AND (sqlc.narg(user_id)::uuid IS NULL OR s.user_id = sqlc.narg(user_id)::uuid)
    AND (sqlc.narg(project_id)::uuid IS NULL OR s.project_id = sqlc.narg(project_id)::uuid)
    AND (sqlc.narg(domain_id)::uuid IS NULL OR p.domain_id = sqlc.narg(domain_id)::uuid)
    AND (sqlc.narg(group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(group_id)::uuid)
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
