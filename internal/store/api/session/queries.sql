-- name: CreateSession :one
INSERT INTO sessions (
    name, session_type, tier, is_preemptible, priority, cluster_mode, cluster_size,
    session_group_id, resource_group_id, project_id, user_id, tag, batch_timeout_sec,
    requested_starts_at, state, callback_url, network_type, network_id,
    agent_selection_policy, handler_options, interpolation, use_sudo,
    recipe_revision_id, recipe_configuration_id, recipe_changed_fields, ingress_on_app_start,
    desired_state, state_changed_at, updated_at
)
VALUES (
    @name, @session_type, @tier, @is_preemptible, @priority, @cluster_mode, @cluster_size,
    sqlc.narg(session_group_id), @resource_group_id, @project_id, @user_id, sqlc.narg(tag), sqlc.narg(batch_timeout_sec),
    sqlc.narg(requested_starts_at), 'pending', sqlc.narg(callback_url), sqlc.narg(network_type), sqlc.narg(network_id),
    @agent_selection_policy, @handler_options::jsonb, sqlc.narg(interpolation)::jsonb, @use_sudo,
    sqlc.narg(recipe_revision_id), sqlc.narg(recipe_configuration_id), @recipe_changed_fields::text[], @ingress_on_app_start,
    'running', now(), now()
)
RETURNING id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id;

-- name: LockStartRecipe :one
-- Holds the recipe a session starts from, so that no delete or purge of it commits before the
-- session, and reads whether it is deleted. No row is a purged recipe.
SELECT r.deleted_at
FROM recipes r
JOIN recipe_revisions v ON v.recipe_id = r.id
JOIN recipe_configurations c ON c.revision_id = v.id
WHERE r.id = @id AND v.id = @revision_id AND c.id = @configuration_id
FOR SHARE OF r;

-- name: GetSession :one
SELECT id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id
FROM sessions
WHERE id = @id;

-- name: LockSession :one
SELECT id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id
FROM sessions
WHERE id = @id
FOR UPDATE;

-- name: UpdateSession :one
UPDATE sessions
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    tag = CASE
        WHEN @clear_tag::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(tag)::varchar, tag)
    END,
    tier = COALESCE(sqlc.narg(tier)::integer, tier),
    updated_at = now()
WHERE id = @id AND state NOT IN ('terminated', 'cancelled')
    AND (sqlc.narg(tier)::integer IS NULL OR state = 'pending')
RETURNING id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id;

-- name: RequestTerminateSession :one
UPDATE sessions
SET desired_state = 'terminated',
    force_requested_at = CASE WHEN @force::boolean THEN COALESCE(force_requested_at, now()) ELSE force_requested_at END,
    updated_at = now()
WHERE id = @id AND state NOT IN ('terminated', 'cancelled')
RETURNING id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id;

-- name: RequestStopSession :one
UPDATE sessions
SET desired_state = 'stopped',
    updated_at = now()
WHERE id = @id AND state NOT IN ('terminating', 'terminated', 'cancelled') AND desired_state <> 'terminated'
RETURNING id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id;

-- name: RequestStartSession :one
UPDATE sessions
SET desired_state = 'running',
    updated_at = now()
WHERE id = @id AND state IN ('stopping', 'stopped') AND desired_state = 'stopped'
RETURNING id, name, session_type, tier, priority, is_preemptible, cluster_mode, cluster_size, tag, callback_url,
    use_sudo, agent_selection_policy, interpolation, batch_timeout_sec, requested_starts_at, network_type, network_id,
    desired_state, state, result, started_at, terminated_at, created_at, updated_at,
    project_id, user_id, resource_group_id, session_group_id, replica_id;

-- name: CreateKernelGroup :one
INSERT INTO kernel_groups (session_id, role, replica_count, image_id, image_name, architecture, shmem, startup_command, bootstrap_script, preopen_ports, cuda_devices, device_model_id,
    runs_image_command, image_command)
VALUES (@session_id, @role, @replica_count, sqlc.narg(image_id), sqlc.narg(image_name), sqlc.narg(architecture), sqlc.narg(shmem),
    sqlc.narg(startup_command), sqlc.narg(bootstrap_script), @preopen_ports::integer[], @cuda_devices, sqlc.narg(device_model_id),
    @runs_image_command, sqlc.narg(image_command)::text[])
RETURNING id;

-- name: CreateKernelGroupEnviron :exec
INSERT INTO kernel_group_environ (kernel_group_id, key, value)
SELECT @kernel_group_id, (@keys::varchar[])[i], (@values::text[])[i]
FROM generate_series(1, cardinality(@keys::varchar[])) AS i;

-- name: CreateKernelGroupResourceSlots :exec
INSERT INTO kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity)
SELECT @kernel_group_id, (@slot_type_ids::uuid[])[i], (@quantities::numeric[])[i]
FROM generate_series(1, cardinality(@slot_type_ids::uuid[])) AS i;

-- name: CreateKernelGroupVFolderMounts :exec
INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
SELECT @kernel_group_id, (@vfolder_ids::uuid[])[i], (@subpaths::text[])[i], (@destinations::text[])[i], (@permissions::varchar[])[i]
FROM generate_series(1, cardinality(@vfolder_ids::uuid[])) AS i;

-- name: CreateKernel :one
INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, uid, main_gid, supplementary_gids, state, state_changed_at, updated_at)
VALUES (@session_id, @kernel_group_id, @cluster_idx, @local_rank, @cluster_hostname, sqlc.narg(uid), sqlc.narg(main_gid), @supplementary_gids::integer[], 'pending', now(), now())
RETURNING id;

-- name: CreateResourceAllocations :exec
INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested)
SELECT @kernel_id::uuid, (@slot_type_ids::uuid[])[i], (@quantities::numeric[])[i]
FROM generate_series(1, cardinality(@slot_type_ids::uuid[])) AS i;

-- name: CreateSessionDependencies :exec
INSERT INTO session_dependencies (session_id, depends_on)
SELECT @session_id, d FROM unnest(@depends_on::uuid[]) AS x(d);

-- name: CreateSessionAgentRelations :exec
INSERT INTO session_agent_relations (session_id, agent_id)
SELECT @session_id, a FROM unnest(@agent_ids::uuid[]) AS x(a);

-- name: GetCreateProject :one
SELECT p.state, p.domain_id, p.resource_policy_id
FROM projects p
WHERE p.id = @id;

-- name: GetCreateUser :one
SELECT u.state, u.role, u.domain_id, u.resource_policy_id
FROM users u
WHERE u.id = @id;

-- name: GetCreateDomain :one
SELECT d.resource_policy_id
FROM domains d
WHERE d.id = @id;

-- name: ListUsableResourceGroups :many
SELECT rg.id
FROM resource_groups rg
JOIN project_resource_group_relations pr ON pr.resource_group_id = rg.id AND pr.project_id = @project_id
JOIN domain_resource_group_relations dr ON dr.resource_group_id = rg.id AND dr.domain_id = @domain_id
WHERE rg.is_active
  AND EXISTS (SELECT 1 FROM entity_memberships em
              JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project' AND pn.entity_id = @project_id
              JOIN virtual_entities un ON un.id = em.member_entity_id AND un.entity_type = 'user' AND un.entity_id = @user_id)
ORDER BY rg.is_default DESC, rg.name
LIMIT 1;

-- name: GetCreateResourceGroup :one
SELECT rg.id, rg.is_active, rg.use_host_network, rg.network_driver, rg.allowed_session_types,
    sp.default_tier, sp.default_priority, sp.default_is_preemptible, sp.default_agent_selection_policy, sp.handler_options,
    sp.cuda_share_unit_memory
FROM resource_groups rg
LEFT JOIN scheduling_profiles sp ON sp.id = rg.scheduling_profile_id
WHERE rg.id = @id;

-- name: IsResourceGroupUsable :one
SELECT EXISTS (SELECT 1 FROM project_resource_group_relations prr WHERE prr.project_id = @project_id AND prr.resource_group_id = @resource_group_id)
   AND EXISTS (SELECT 1 FROM domain_resource_group_relations drr WHERE drr.domain_id = @domain_id AND drr.resource_group_id = @resource_group_id)
   AND EXISTS (SELECT 1 FROM entity_memberships em
               JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project' AND pn.entity_id = @project_id
               JOIN virtual_entities un ON un.id = em.member_entity_id AND un.entity_type = 'user' AND un.entity_id = @user_id)
   AND EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = @resource_group_id AND rg.is_active) AS usable;

-- name: GetResourcePolicy :one
SELECT id, has_pending_resource_limit, max_containers_per_session, max_pending_session_count, max_tier,
    allow_sudo, container_uid_min, container_uid_max
FROM resource_policies
WHERE id = @id;

-- name: ListPendingResourceLimits :many
SELECT t.slot_name, p.quantity::text AS quantity
FROM resource_policy_slots p
JOIN resource_slot_types t ON t.id = p.resource_slot_type_id
WHERE p.resource_policy_id = @resource_policy_id AND p.limit_type = 'pending' AND p.quantity IS NOT NULL;

-- name: CountPendingSessions :one
SELECT count(*)::integer
FROM sessions s
JOIN projects p ON p.id = s.project_id
WHERE s.state = 'pending'
    AND (sqlc.narg(user_id)::uuid IS NULL OR s.user_id = sqlc.narg(user_id))
    AND (sqlc.narg(project_id)::uuid IS NULL OR s.project_id = sqlc.narg(project_id))
    AND (sqlc.narg(domain_id)::uuid IS NULL OR p.domain_id = sqlc.narg(domain_id))
    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id));

-- name: ListPendingRequestedSlots :many
SELECT t.slot_name, sum(ra.requested)::text AS requested
FROM sessions s
JOIN projects p ON p.id = s.project_id
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations ra ON ra.kernel_id = k.id
JOIN resource_slot_types t ON t.id = ra.resource_slot_type_id
WHERE s.state = 'pending'
    AND (sqlc.narg(user_id)::uuid IS NULL OR s.user_id = sqlc.narg(user_id))
    AND (sqlc.narg(project_id)::uuid IS NULL OR s.project_id = sqlc.narg(project_id))
    AND (sqlc.narg(domain_id)::uuid IS NULL OR p.domain_id = sqlc.narg(domain_id))
    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id))
GROUP BY t.slot_name;

-- name: LockCreateOwners :exec
SELECT pg_advisory_xact_lock(hashtextextended('session_create:' || x.id::text, 0))
FROM (SELECT DISTINCT unnest(@owner_ids::uuid[]) AS id ORDER BY 1) AS x;

-- name: ListResourceSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]) AND enabled;

-- name: ListRequiredResourceSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE required AND enabled
ORDER BY rank;

-- name: GetCreateImage :one
-- service_ports is the label an administrator set, or else the scanned one.
SELECT id, name, architecture, state, entrypoint, cmd,
    COALESCE(CASE WHEN label_overrides ? @label::text THEN label_overrides ->> @label::text ELSE labels ->> @label::text END, '')::text AS service_ports
FROM images
WHERE id = @id;

-- name: GetCreateNetwork :one
SELECT id, project_id, state, (desired_state IS NOT NULL)::bool AS purge_requested, (owner_session_id IS NOT NULL)::bool AS owned
FROM networks
WHERE id = @id;

-- name: SetNetworkOwner :exec
UPDATE networks SET owner_session_id = @session_id WHERE id = @id;

-- name: InsertSessionNetwork :one
-- The network a volatile session of more than one kernel owns, in the state creating.
INSERT INTO networks (name, driver, project_id, state, state_changed_at)
VALUES (@name, @driver, @project_id, 'creating', now())
RETURNING id;

-- name: GetCreateSessionGroup :one
SELECT id, project_id, owner_user_id, deleted_at
FROM session_groups
WHERE id = @id;

-- name: CountExistingSessions :one
SELECT count(*)::integer
FROM sessions
WHERE id = ANY(@ids::uuid[]);

-- name: ListExistingVFolders :many
SELECT id, name
FROM vfolders
WHERE id = ANY(@ids::uuid[]) AND state NOT IN ('deleted', 'purging');

-- name: CountAgentsOfResourceGroup :one
SELECT count(*)::integer
FROM agents
WHERE id = ANY(@ids::uuid[]) AND resource_group_id = @resource_group_id;

-- name: LockDeviceModels :exec
SELECT id FROM device_models WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: CountDeviceModelsOfResourceGroup :one
-- A device that is gone counts too: a session of its model waits for it.
SELECT count(DISTINCT d.device_model_id)::integer
FROM agent_devices d
JOIN agents a ON a.id = d.agent_id
WHERE a.resource_group_id = @resource_group_id AND d.device_model_id = ANY(@ids::uuid[]);

-- name: LookupUnfinishedSessionName :one
SELECT id
FROM sessions
WHERE user_id = @user_id AND name = @name AND state NOT IN ('terminated', 'cancelled');

-- name: ListKernelGroups :many
SELECT id, session_id, role, replica_count, image_id, image_name, architecture, shmem, startup_command, bootstrap_script, preopen_ports, cuda_devices, device_model_id, runs_image_command, created_at
FROM kernel_groups
WHERE session_id = ANY(@session_ids::uuid[])
ORDER BY session_id, (role = 'main') DESC, role;

-- name: ListKernels :many
SELECT k.id, k.session_id, k.kernel_group_id, g.role, k.cluster_idx, k.local_rank, k.cluster_hostname, k.agent_id,
    k.is_current, k.state, k.state_changed_at, k.result, k.exit_code, k.started_at, k.terminated_at, k.created_at, k.updated_at
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.session_id = ANY(@session_ids::uuid[])
ORDER BY k.session_id, k.local_rank, k.created_at, k.id;

-- name: ListKernelOwners :many
SELECT id, session_id
FROM kernels
WHERE id = ANY(@ids::uuid[]);

-- name: ListKernelGroupOwners :many
SELECT id, session_id
FROM kernel_groups
WHERE id = ANY(@ids::uuid[]);

-- name: SumCurrentAllocations :many
SELECT t.slot_name, sum(ra.requested)::text AS requested, coalesce(sum(ra.used)::text, '')::text AS used
FROM kernels k
JOIN resource_allocations ra ON ra.kernel_id = k.id
JOIN resource_slot_types t ON t.id = ra.resource_slot_type_id
WHERE k.session_id = @session_id AND k.is_current
GROUP BY t.slot_name
ORDER BY t.slot_name;

-- name: GetSessionDomain :one
SELECT p.domain_id
FROM sessions s
JOIN projects p ON p.id = s.project_id
WHERE s.id = @id;

-- name: ListSessionDependencies :many
SELECT session_id, depends_on
FROM session_dependencies
WHERE session_id = ANY(@session_ids::uuid[])
ORDER BY session_id, depends_on;

-- name: ListSessionWaitReasons :many
-- Why each pending session of the ids waits. A row a session left behind when it left pending
-- is not read.
SELECT w.session_id, w.kind, w.message, w.depends_on
FROM session_wait_reasons w
JOIN sessions s ON s.id = w.session_id
WHERE w.session_id = ANY(@session_ids::uuid[]) AND s.state = 'pending';

-- name: ListSessionLimitPolicies :many
-- The resource policies of the scope of the limit each session waits for: the one of the owner,
-- the project or the domain for every resource group and the one of its connection to the
-- resource group of the session. It is the set of ApplicablePolicies of the worker store.
WITH t AS (
    SELECT s.id, s.user_id, s.project_id, s.resource_group_id, p.domain_id, w.limit_scope
    FROM session_wait_reasons w
    JOIN sessions s ON s.id = w.session_id
    JOIN projects p ON p.id = s.project_id
    WHERE w.session_id = ANY(@session_ids::uuid[])
)
SELECT t.id AS session_id, rp.id AS policy_id
FROM t
JOIN users u ON u.id = t.user_id
JOIN resource_policies rp ON rp.id = u.resource_policy_id
WHERE t.limit_scope = 'user'
UNION ALL
SELECT t.id, rp.id
FROM t
JOIN user_resource_group_assignments a ON a.user_id = t.user_id AND a.resource_group_id = t.resource_group_id
JOIN resource_policies rp ON rp.id = a.resource_policy_id
WHERE t.limit_scope = 'user'
UNION ALL
SELECT t.id, rp.id
FROM t
JOIN projects p ON p.id = t.project_id
JOIN resource_policies rp ON rp.id = p.resource_policy_id
WHERE t.limit_scope = 'project'
UNION ALL
SELECT t.id, rp.id
FROM t
JOIN project_resource_group_assignments a ON a.project_id = t.project_id AND a.resource_group_id = t.resource_group_id
JOIN resource_policies rp ON rp.id = a.resource_policy_id
WHERE t.limit_scope = 'project'
UNION ALL
SELECT t.id, rp.id
FROM t
JOIN domains d ON d.id = t.domain_id
JOIN resource_policies rp ON rp.id = d.resource_policy_id
WHERE t.limit_scope = 'domain'
UNION ALL
SELECT t.id, rp.id
FROM t
JOIN domain_resource_group_assignments a ON a.domain_id = t.domain_id AND a.resource_group_id = t.resource_group_id
JOIN resource_policies rp ON rp.id = a.resource_policy_id
WHERE t.limit_scope = 'domain';

-- name: ListSessionDomains :many
SELECT s.id, p.domain_id, s.recipe_revision_id, s.recipe_configuration_id, s.recipe_changed_fields
FROM sessions s
JOIN projects p ON p.id = s.project_id
WHERE s.id = ANY(@session_ids::uuid[]);

-- name: ListMainKernelGroups :many
SELECT session_id, id
FROM kernel_groups
WHERE session_id = ANY(@session_ids::uuid[]) AND role = 'main';

-- name: SumCurrentAllocationsOfSessions :many
SELECT k.session_id, t.slot_name, sum(ra.requested)::text AS requested, coalesce(sum(ra.used)::text, '')::text AS used
FROM kernels k
JOIN resource_allocations ra ON ra.kernel_id = k.id
JOIN resource_slot_types t ON t.id = ra.resource_slot_type_id
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current
GROUP BY k.session_id, t.slot_name
ORDER BY k.session_id, t.slot_name;

-- name: ListSessionApps :many
SELECT session_id, name, protocol, port, ingress_gateway_group_id
FROM session_apps
WHERE session_id = ANY(@session_ids::uuid[])
ORDER BY session_id, port, name;

-- name: ListSessionAgentRelations :many
SELECT session_id, agent_id
FROM session_agent_relations
WHERE session_id = ANY(@session_ids::uuid[])
ORDER BY session_id, agent_id;

-- name: ProjectsOfDomains :many
SELECT id
FROM projects
WHERE domain_id = ANY(@domain_ids::uuid[])
ORDER BY id;

-- name: ComputeAgents :many
-- The agents of the resource group a session may be placed on: schedulable, with an alive
-- runtime object and no node label value the group does not select. The rule that picks among them is session.Placement, which
-- follows the placement of the worker: by id, as FindAgents orders them, and Placement.Eligible
-- puts the designated ones first.
SELECT a.id, a.architecture
FROM agents a
WHERE a.resource_group_id = @resource_group_id AND a.schedulable
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive')
ORDER BY a.id;

-- name: ComputeAgentFree :many
-- The free quantity of each slot of the agents: capacity less what is prereserved, reserved and
-- used.
SELECT r.agent_id, t.slot_name, (r.capacity - r.prereserved - r.reserved - r.used)::text AS free
FROM agent_resources r
JOIN resource_slot_types t ON t.id = r.resource_slot_type_id
WHERE r.agent_id = ANY(@agent_ids::uuid[]);

-- name: RecordUserDirectories :many
-- The user directories of the user in the `.local` vfolders of projects the session mounts: a missing one is made creating, whatever the state of the vfolder. It returns the rows it made.
INSERT INTO vfolder_user_directories (vfolder_id, user_id, state)
SELECT DISTINCT v.id, @user_id::uuid, 'creating'
FROM kernel_groups g
JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
JOIN vfolders v ON v.id = m.vfolder_id AND v.name = '.local'
JOIN projects p ON p.id = v.project_id AND p.type <> 'personal'
WHERE g.session_id = @session_id
ON CONFLICT (vfolder_id, user_id) DO NOTHING
RETURNING id;

-- name: ResetUserDirectories :many
-- The failed user directories of the user in the `.local` vfolders of projects the session mounts, except one whose code is in final_codes (another owner, the vfolder failed: nothing a new request changes), are set back to creating. The rows are locked in id order first, so two creates of one user reset a row once. It returns the rows it reset.
WITH targets AS (
    SELECT d.id
    FROM vfolder_user_directories d
    WHERE d.user_id = @user_id::uuid AND d.state = 'failed' AND COALESCE(d.failure_code, '') <> ALL(@final_codes::text[])
        AND d.vfolder_id IN (
            SELECT v.id
            FROM kernel_groups g
            JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
            JOIN vfolders v ON v.id = m.vfolder_id AND v.name = '.local'
            JOIN projects p ON p.id = v.project_id AND p.type <> 'personal'
            WHERE g.session_id = @session_id)
    ORDER BY d.id
    FOR UPDATE OF d
)
UPDATE vfolder_user_directories d
SET state = 'creating', failure_code = NULL, updated_at = now()
FROM targets t
WHERE d.id = t.id AND d.state = 'failed'
RETURNING d.id;

-- name: ForgetUserDirectoryOperations :exec
-- The report of the earlier operation of a reset user directory is not the report of the next one: the observation is cleared. The attempt state is the Storage Proxy client's: it is dead once the final failed state was read.
UPDATE runtime_objects o
SET observed_state = NULL, observed_at = NULL, observed = '{}'
FROM vfolder_user_directories d
WHERE d.id = ANY(@ids::uuid[])
    AND o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text;

-- name: ListKernelDeviceRecords :many
-- What session.KernelDeviceRecord reads of each kernel.
SELECT k.id, k.session_id, k.state, (k.started_at IS NOT NULL)::bool AS started, (k.exit_code IS NOT NULL)::bool AS exited,
    (g.cuda_devices > 0 OR EXISTS (
        SELECT 1 FROM resource_allocations al
        JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
        WHERE al.kernel_id = k.id AND t.slot_name LIKE ANY(@gpu_slot_patterns::text[]) AND al.requested > 0
    ))::bool AS gpu
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.id = ANY(@ids::uuid[]);

-- name: ListKernelDevices :many
SELECT kd.id, kd.kernel_id::uuid AS kernel_id, trim_scale(kd.memory)::text AS memory, kd.agent_device_id, d.agent_id, d.device_model_id,
    d.device_uuid, d.driver, d.pool, d.device_name, d.attributes
FROM kernel_devices kd
JOIN agent_devices d ON d.id = kd.agent_device_id
WHERE kd.kernel_id = ANY(@kernel_ids::uuid[])
ORDER BY kd.kernel_id, d.driver, d.pool, d.device_name, kd.id;

-- name: ListKernelDeviceOwners :many
SELECT kd.id, kd.kernel_id::uuid AS kernel_id, k.session_id
FROM kernel_devices kd
JOIN kernels k ON k.id = kd.kernel_id
WHERE kd.id = ANY(@ids::uuid[]);

-- name: CreateSessionApps :exec
INSERT INTO session_apps (session_id, name, protocol, port)
SELECT @session_id, (@names::text[])[i], (@protocols::text[])[i], (@ports::integer[])[i]
FROM generate_series(1, cardinality(@names::text[])) AS i;

-- name: SetSessionAppGroup :exec
UPDATE session_apps
SET ingress_gateway_group_id = @ingress_gateway_group_id
WHERE session_id = @session_id AND name = @name;

-- name: GetMainKernel :one
SELECT k.id
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.session_id = @session_id AND g.role = 'main' AND k.is_current
ORDER BY k.local_rank
LIMIT 1;

-- name: SupersedeSessionAppRequests :exec
-- Only a pending request: the worker is handling a running one.
UPDATE session_app_requests
SET status = 'superseded', updated_at = now()
WHERE kernel_id = @kernel_id AND app_name = @app_name AND status = 'pending';

-- name: CreateSessionAppRequest :one
INSERT INTO session_app_requests (session_id, kernel_id, app_name, operation, arguments, environ)
VALUES (@session_id, @kernel_id, @app_name, @operation, @arguments, @environ)
RETURNING id, session_id, kernel_id, app_name, operation, arguments, environ, status, error_message, created_at, updated_at;

-- name: GetSessionAppRequest :one
SELECT id, session_id, kernel_id, app_name, operation, arguments, environ, status, error_message, created_at, updated_at
FROM session_app_requests
WHERE id = @id;

-- name: GetSessionAppStart :one
-- What a start of an app reads to decide whether it makes the ingress of the app.
SELECT project_id, (replica_id IS NOT NULL)::boolean AS is_replica, ingress_on_app_start, state, desired_state
FROM sessions
WHERE id = @id;

-- name: ListSessionAppIngresses :many
-- The ingress of each app of the sessions that has one.
SELECT entity_id AS session_id, app_name::text AS app_name, ingress_id
FROM ingress_backends
WHERE entity_type = 'session' AND entity_id = ANY(@session_ids::uuid[]) AND port IS NULL AND app_name IS NOT NULL;
