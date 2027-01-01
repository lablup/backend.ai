-- name: ListAllocationsByID :many
SELECT a.id, a.kernel_id::uuid AS kernel_id, t.slot_name,
    trim_scale(a.requested)::text AS requested,
    trim_scale(a.prereserved)::text AS prereserved,
    trim_scale(a.reserved)::text AS reserved,
    trim_scale(COALESCE(a.used, 0))::text AS used,
    (a.used IS NOT NULL)::boolean AS has_used,
    a.prereserved_at, a.reserved_at, a.used_at, a.freed_at, a.created_at
FROM resource_allocations a
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE a.id = ANY(@ids::uuid[]) AND a.kernel_id IS NOT NULL;

-- name: GetKernelSession :one
SELECT session_id FROM kernels WHERE id = @id;

-- name: SlotNamesByID :many
SELECT id, slot_name FROM resource_slot_types WHERE id = ANY(@ids::uuid[]);

-- name: KernelIDsOfSessions :many
-- The kernels of the sessions of the sessions. A set resource group argument limits the sessions to it.
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.id = ANY(@session_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR s.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: CurrentKernelIDsOfSession :many
-- The current kernels of one session.
SELECT k.id
FROM kernels k
WHERE k.session_id = @session_id::uuid AND k.is_current;

-- name: KernelIDsOfUsers :many
-- The kernels of the sessions of the users. A set resource group argument limits the sessions to it.
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.user_id = ANY(@user_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR s.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: KernelIDsOfProjects :many
-- The kernels of the sessions of the projects. A set resource group argument limits the sessions to it.
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.project_id = ANY(@project_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR s.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: KernelIDsOfDomains :many
-- The kernels of the sessions of the domains. A set resource group argument limits the sessions to it.
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
WHERE p.domain_id = ANY(@domain_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR s.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: KernelIDsOfResourceGroups :many
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE s.resource_group_id = ANY(@group_ids::uuid[]);

-- name: ReplicaIDsOfUsers :many
-- The replicas that run without a session, of the deployments of the users. A set resource group argument limits the deployments to it.
SELECT r.id
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.runtime_id IS NOT NULL AND d.owner_id = ANY(@user_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR d.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: ReplicaIDsOfProjects :many
-- The replicas that run without a session, of the deployments of the projects. A set resource group argument limits the deployments to it.
SELECT r.id
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.runtime_id IS NOT NULL AND d.project_id = ANY(@project_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR d.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: ReplicaIDsOfDomains :many
-- The replicas that run without a session, of the deployments of the domains. A set resource group argument limits the deployments to it.
SELECT r.id
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.runtime_id IS NOT NULL AND d.domain_id = ANY(@domain_ids::uuid[])
    AND (sqlc.narg(group_ids)::uuid[] IS NULL OR d.resource_group_id = ANY(sqlc.narg(group_ids)::uuid[]));

-- name: ReplicaIDsOfResourceGroups :many
-- The replicas that run without a session, of the deployments of the resource groups.
SELECT r.id
FROM replicas r
JOIN deployments d ON d.id = r.deployment_id
WHERE r.runtime_id IS NOT NULL AND d.resource_group_id = ANY(@group_ids::uuid[]);

-- name: ListSlotTypes :many
SELECT slot_name FROM resource_slot_types WHERE enabled ORDER BY rank, slot_name;

-- name: GetProjectDomain :one
SELECT domain_id FROM projects WHERE id = @id;

-- name: GetResourceGroupUsability :one
-- The facts that make a resource group usable by a user in a project. "exists" ignores the state of the user and of the group.
SELECT EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = @resource_group_id) AS group_exists,
       EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = @resource_group_id AND rg.is_active) AS group_active,
       EXISTS (SELECT 1 FROM project_resource_group_relations prr WHERE prr.project_id = @project_id AND prr.resource_group_id = @resource_group_id) AS assigned_to_project,
       EXISTS (SELECT 1 FROM domain_resource_group_relations drr WHERE drr.domain_id = @domain_id AND drr.resource_group_id = @resource_group_id) AS assigned_to_domain,
       EXISTS (SELECT 1 FROM entity_memberships em
               JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project' AND pn.entity_id = @project_id
               JOIN virtual_entities un ON un.id = em.member_entity_id AND un.entity_type = 'user' AND un.entity_id = @user_id) AS project_member,
       EXISTS (SELECT 1 FROM users u WHERE u.id = @user_id) AS user_exists;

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

-- name: OccupiedByUser :many
-- The quantity the sessions of the user occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[]) AND s.user_id = @user_id
GROUP BY t.slot_name;

-- name: OccupiedByUserInGroup :many
-- The quantity the sessions of the user in the resource group occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[]) AND s.user_id = @user_id AND s.resource_group_id = @group_id
GROUP BY t.slot_name;

-- name: OccupiedByProject :many
-- The quantity the sessions of the project occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[]) AND s.project_id = @project_id
GROUP BY t.slot_name;

-- name: OccupiedByProjectInGroup :many
-- The quantity the sessions of the project in the resource group occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[]) AND s.project_id = @project_id AND s.resource_group_id = @group_id
GROUP BY t.slot_name;

-- name: OccupiedByDomain :many
-- The quantity the sessions of the domain occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN projects p ON p.id = s.project_id
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[]) AND p.domain_id = @domain_id
GROUP BY t.slot_name;

-- name: OccupiedByDomainInGroup :many
-- The quantity the sessions of the domain in the resource group occupy, as the scheduler counts it against a resource
-- policy: the requested quantity of the current kernels of the sessions in a holding state.
SELECT t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM sessions s
JOIN projects p ON p.id = s.project_id
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[]) AND p.domain_id = @domain_id AND s.resource_group_id = @group_id
GROUP BY t.slot_name;

-- name: GroupUsage :many
-- Capacity, occupied, free and the largest free of one agent count the alive agents that are schedulable and
-- have no node label value the group does not select.
SELECT t.slot_name AS slot_name,
    trim_scale(COALESCE(sum(r.capacity), 0))::text AS capacity,
    trim_scale(COALESCE(sum(r.prereserved + r.reserved + r.used), 0))::text AS used,
    trim_scale(COALESCE(sum(r.capacity - r.prereserved - r.reserved - r.used), 0))::text AS free,
    trim_scale(COALESCE(max(r.capacity - r.prereserved - r.reserved - r.used), 0))::text AS max_per_node
FROM agents a
JOIN agent_resources r ON r.agent_id = a.id
JOIN resource_slot_types t ON t.id = r.resource_slot_type_id
WHERE a.resource_group_id = @group_id
    AND a.schedulable
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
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
