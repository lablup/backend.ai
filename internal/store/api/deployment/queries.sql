-- name: GetDeployment :one
SELECT d.id,
       d.name,
       d.domain_id,
       d.project_id,
       d.resource_group_id,
       d.creator_id,
       d.owner_id,
       d.tags,
       d.desired_state,
       d.state,
       d.target_revision_id,
       d.primary_replica_group_id,
       d.target_replica_group_id,
       d.replica_count,
       d.desired_replica_count,
       d.open_to_public,
       d.route_port,
       d.url,
       d.strategy,
       d.strategy_settings,
       d.revision_history_limit,
       d.deploying_timeout_seconds,
       d.agent_selection_policy,
       d.managed_by,
       d.created_at,
       d.updated_at,
       d.terminated_at,
       rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id;

-- name: GetDeployments :many
SELECT d.id,
       d.name,
       d.domain_id,
       d.project_id,
       d.resource_group_id,
       d.creator_id,
       d.owner_id,
       d.tags,
       d.desired_state,
       d.state,
       d.target_revision_id,
       d.primary_replica_group_id,
       d.target_replica_group_id,
       d.replica_count,
       d.desired_replica_count,
       d.open_to_public,
       d.route_port,
       d.url,
       d.strategy,
       d.strategy_settings,
       d.revision_history_limit,
       d.deploying_timeout_seconds,
       d.agent_selection_policy,
       d.managed_by,
       d.created_at,
       d.updated_at,
       d.terminated_at,
       rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = ANY(@ids::uuid[]);

-- name: LockDeployment :one
SELECT d.id,
       d.name,
       d.domain_id,
       d.project_id,
       d.resource_group_id,
       d.creator_id,
       d.owner_id,
       d.tags,
       d.desired_state,
       d.state,
       d.target_revision_id,
       d.primary_replica_group_id,
       d.target_replica_group_id,
       d.replica_count,
       d.desired_replica_count,
       d.open_to_public,
       d.route_port,
       d.url,
       d.strategy,
       d.strategy_settings,
       d.revision_history_limit,
       d.deploying_timeout_seconds,
       d.agent_selection_policy,
       d.managed_by,
       d.created_at,
       d.updated_at,
       d.terminated_at,
       rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id
FOR UPDATE OF d;

-- name: ListCurrentRevisions :many
SELECT d.id, rg.current_revision_id
FROM deployments d
JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = ANY(@ids::uuid[]) AND rg.current_revision_id IS NOT NULL;

-- name: ListDeploymentActiveRevisions :many
SELECT d.id, rg.current_revision_id, d.target_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = ANY(@ids::uuid[]);

-- name: UpdateDeployment :one
UPDATE deployments
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    tags = COALESCE(sqlc.narg(tags)::varchar[], tags),
    open_to_public = COALESCE(sqlc.narg(open_to_public)::boolean, open_to_public),
    route_port = CASE WHEN @clear_route_port::boolean THEN NULL ELSE COALESCE(sqlc.narg(route_port)::int, route_port) END,
    -- The time of the write, not of the transaction: a route read before it is older.
    route_changed_at = CASE
        WHEN (CASE WHEN @clear_route_port::boolean THEN NULL ELSE COALESCE(sqlc.narg(route_port)::int, route_port) END) IS DISTINCT FROM route_port
            OR COALESCE(sqlc.narg(open_to_public)::boolean, open_to_public) IS DISTINCT FROM open_to_public
            THEN clock_timestamp()
        ELSE route_changed_at
    END,
    replica_count = COALESCE(sqlc.narg(replica_count)::int, replica_count),
    desired_replica_count = CASE
        WHEN sqlc.narg(replica_count)::int IS NOT NULL THEN NULL
        ELSE desired_replica_count
    END,
    strategy = COALESCE(sqlc.narg(strategy)::varchar, strategy),
    strategy_settings = COALESCE(sqlc.narg(strategy_settings)::jsonb, strategy_settings),
    revision_history_limit = COALESCE(sqlc.narg(revision_history_limit)::int, revision_history_limit),
    deploying_timeout_seconds = COALESCE(sqlc.narg(deploying_timeout_seconds)::int, deploying_timeout_seconds),
    agent_selection_policy = COALESCE(sqlc.narg(agent_selection_policy)::varchar, agent_selection_policy),
    updated_at = now()
WHERE deployments.id = @id AND deployments.desired_state <> 'terminated'
RETURNING deployments.id;

-- name: TerminateDeployment :one
UPDATE deployments
SET desired_state = 'terminated',
    force_requested_at = CASE WHEN @force::boolean THEN now() ELSE force_requested_at END,
    updated_at = now()
WHERE id = @id AND desired_state <> 'terminated'
RETURNING id;

-- name: LockProjectForDeployment :one
-- The project row is held until the end of the transaction, so the creates of one project run one after the other.
SELECT p.id, p.domain_id, p.state
FROM projects p
WHERE p.id = @id
FOR NO KEY UPDATE;

-- name: ResourceGroupIsActive :one
SELECT g.is_active
FROM resource_groups g
WHERE g.id = @id;

-- name: CreateDeployment :one
INSERT INTO deployments (name, domain_id, project_id, resource_group_id, creator_id, owner_id, tags, desired_state, state,
    state_changed_at, replica_count, open_to_public, route_port, strategy, strategy_settings, revision_history_limit, updated_at,
    managed_by)
VALUES (@name, @domain_id, @project_id, @resource_group_id, @creator_id, @owner_id, @tags::varchar[], 'ready', 'pending',
    now(), @replica_count, @open_to_public, sqlc.narg(route_port), @strategy, @strategy_settings::jsonb, @revision_history_limit, now(),
    sqlc.narg(managed_by))
RETURNING id;

-- name: InsertSessionGroup :one
INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
VALUES (@project_id, @owner_id, 'spread', 'preferred')
RETURNING id;

-- name: InsertPrimaryReplicaGroup :one
-- The primary group of a new deployment holds the whole traffic and no revision: the worker fills it.
INSERT INTO replica_groups (deployment_id, desired_current_replica_count, desired_target_replica_count, traffic_weight,
    session_group_id, state, state_changed_at)
VALUES (@deployment_id, 0, 0, 100, @session_group_id, 'ready', now())
RETURNING id;

-- name: SetDeploymentGroupAndRevision :exec
UPDATE deployments
SET primary_replica_group_id = @primary_replica_group_id,
    target_revision_id = @target_revision_id,
    updated_at = now()
WHERE id = @id;

-- name: CountAgents :one
SELECT count(*)::bigint AS n
FROM agents a
WHERE a.id = ANY(@ids::uuid[]);

-- name: AgentsOutsideResourceGroup :many
-- The agents of ids that are not in the resource group.
SELECT i.id
FROM agents i
WHERE i.id = ANY(@ids::uuid[]) AND i.resource_group_id <> @resource_group_id
ORDER BY i.id;

-- name: GetRevisionPreset :one
SELECT p.runtime_variant_id, p.image_id, p.cluster_mode, p.cluster_size, p.resource_opts, p.startup_command,
    p.bootstrap_script, p.environ, p.model_definition, p.replica_count, p.open_to_public, p.revision_history_limit,
    p.strategy, p.strategy_settings
FROM deployment_revision_presets p
WHERE p.id = @id;

-- name: ListRevisionPresetImages :many
-- The images of the revision presets of ids, for the READ a request that names no image needs.
SELECT p.id, p.image_id
FROM deployment_revision_presets p
WHERE p.id = ANY(@ids::uuid[]);

-- name: ListRevisionPresetSlots :many
SELECT s.resource_slot_type_id, t.slot_name, s.quantity::text AS quantity
FROM deployment_revision_preset_resource_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.deployment_revision_preset_id = @preset_id
ORDER BY s.resource_slot_type_id;

-- name: ListRevisionPresetValues :many
SELECT v.runtime_variant_preset_id, v.value
FROM deployment_revision_preset_values v
WHERE v.deployment_revision_preset_id = @preset_id
ORDER BY v.runtime_variant_preset_id;

-- name: RuntimeVariantExists :one
SELECT EXISTS (SELECT 1 FROM runtime_variants v WHERE v.id = @id) AS found;

-- name: ListRuntimeVariantPresetsOf :many
-- The runtime variant presets of ids, with the variant they belong to, for the check of the values of a revision.
SELECT p.id, p.runtime_variant_id, p.preset_target, p.value_type, p.key
FROM runtime_variant_presets p
WHERE p.id = ANY(@ids::uuid[]);

-- name: ListResourceSlotTypesByName :many
SELECT t.id, t.slot_name
FROM resource_slot_types t
WHERE t.slot_name = ANY(@names::text[]) AND t.enabled;

-- name: GetResourceGroupCudaShareUnit :one
-- NULL for a resource group with no scheduling profile.
SELECT sp.cuda_share_unit_memory
FROM resource_groups rg
LEFT JOIN scheduling_profiles sp ON sp.id = rg.scheduling_profile_id
WHERE rg.id = @id;

-- name: ListRequiredSlotNames :many
SELECT slot_name
FROM resource_slot_types
WHERE required AND enabled
ORDER BY rank;

-- name: ListResourceSlotTypesByID :many
SELECT t.id, t.slot_name, (t.required AND t.enabled)::boolean AS required
FROM resource_slot_types t
WHERE t.id = ANY(@ids::uuid[]);

-- name: LockDeviceModel :many
-- One row when the device model exists. A merge or a purge of it waits.
SELECT m.id FROM device_models m WHERE m.id = @id FOR KEY SHARE;

-- name: DeviceModelOfResourceGroup :one
-- A device that is gone counts too: a session of its model waits for it.
SELECT EXISTS (
    SELECT 1
    FROM agent_devices d
    JOIN agents a ON a.id = d.agent_id
    WHERE a.resource_group_id = @resource_group_id AND d.device_model_id = @device_model_id) AS found;

-- name: ImageExists :one
SELECT EXISTS (SELECT 1 FROM images i WHERE i.id = @id AND i.state = 'ready') AS found;

-- name: VFoldersExist :many
SELECT v.id
FROM vfolders v
WHERE v.id = ANY(@ids::uuid[]) AND v.state = 'ready';

-- name: LockDeploymentForRevision :one
-- The deployment row is held, so the revision numbers of one deployment are given one after the other.
SELECT d.id, d.name, d.managed_by, d.desired_state, d.revision_history_limit, d.target_revision_id,
    d.resource_group_id, d.open_to_public, d.route_port, rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id
FOR UPDATE OF d;

-- name: NextRevisionNumber :one
SELECT COALESCE(MAX(v.revision_number), 0)::int + 1 AS revision_number
FROM deployment_revisions v
WHERE v.deployment_id = @deployment_id;

-- name: CreateRevision :one
INSERT INTO deployment_revisions (deployment_id, revision_number, image_id, resource_group_id, cluster_mode, cluster_size,
    resource_opts, environ, startup_command,
    bootstrap_script, callback_url, termination_grace_period, health_check_port, health_check_path,
    health_check_interval, health_check_max_retries, health_check_initial_delay, health_check_max_wait_time,
    health_check_expected_status_code, metrics_port, metrics_path, device_model_id, recipe_revision_id,
    recipe_configuration_id, recipe_changed_fields, cuda_devices)
VALUES (@deployment_id, @revision_number, @image_id, @resource_group_id, @cluster_mode, @cluster_size,
    @resource_opts::jsonb, @environ::jsonb, @startup_command, @bootstrap_script, @callback_url,
    @termination_grace_period, sqlc.narg(health_check_port), sqlc.narg(health_check_path),
    sqlc.narg(health_check_interval), sqlc.narg(health_check_max_retries), sqlc.narg(health_check_initial_delay),
    sqlc.narg(health_check_max_wait_time), sqlc.narg(health_check_expected_status_code), sqlc.narg(metrics_port),
    sqlc.narg(metrics_path), sqlc.narg(device_model_id), sqlc.narg(recipe_revision_id),
    sqlc.narg(recipe_configuration_id), @recipe_changed_fields::text[], @cuda_devices)
RETURNING id;

-- name: InsertRevisionSlots :exec
INSERT INTO deployment_revision_resource_slots (deployment_revision_id, resource_slot_type_id, quantity)
VALUES (@revision_id, @resource_slot_type_id, @quantity::numeric);

-- name: InsertRevisionMounts :exec
INSERT INTO deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
VALUES (@revision_id, @vfolder_id, @mount_destination, @mount_permission, @subpath);

-- name: SetTargetRevision :execrows
-- The target revision of a deployment whose termination is not requested.
UPDATE deployments
SET target_revision_id = @revision_id, updated_at = now()
WHERE id = @id AND desired_state <> 'terminated';

-- name: PruneRevisions :execrows
-- Removes the revisions past the limit, the newest kept: not the target revision and not a revision a replica
-- group or a replica that has not ended uses.
DELETE FROM deployment_revisions v
WHERE v.deployment_id = @deployment_id
    AND v.id NOT IN (
        SELECT k.id FROM deployment_revisions k WHERE k.deployment_id = @deployment_id ORDER BY k.revision_number DESC LIMIT @keep::int)
    AND v.id IS DISTINCT FROM (SELECT d.target_revision_id FROM deployments d WHERE d.id = @deployment_id)
    AND NOT EXISTS (SELECT 1 FROM replica_groups g WHERE g.deployment_id = @deployment_id AND v.id IN (g.current_revision_id, g.target_revision_id))
    AND NOT EXISTS (SELECT 1 FROM replicas r WHERE r.deployment_id = @deployment_id AND r.revision_id = v.id AND r.state <> 'terminated');

-- name: GetRevision :one
SELECT v.id, v.deployment_id, v.revision_number, v.image_id, v.resource_group_id, v.cluster_mode, v.cluster_size,
    v.resource_opts, v.runtime_variant_id, v.environ, v.model_vfolder_id, v.model_mount_destination, v.model_mount_subpath,
    v.model_mount_permission, v.model_definition_path, v.model_definition, v.startup_command, v.bootstrap_script,
    v.callback_url, v.termination_grace_period, v.revision_preset_id, v.health_check_port, v.health_check_path,
    v.health_check_interval, v.health_check_max_retries, v.health_check_initial_delay, v.health_check_max_wait_time,
    v.health_check_expected_status_code, v.metrics_port, v.metrics_path, v.device_model_id, v.created_at,
    v.recipe_revision_id, v.recipe_configuration_id, v.recipe_changed_fields, v.cuda_devices
FROM deployment_revisions v
WHERE v.id = @id;

-- name: ListRevisionSlots :many
SELECT s.deployment_revision_id, s.resource_slot_type_id, s.quantity::text AS quantity
FROM deployment_revision_resource_slots s
WHERE s.deployment_revision_id = ANY(@revision_ids::uuid[])
ORDER BY s.deployment_revision_id, s.resource_slot_type_id;

-- name: ListJudgedRevisionSlots :many
--- The slots of a revision, with whether each is required and enabled.
SELECT t.slot_name, s.quantity::text AS quantity, (t.required AND t.enabled)::boolean AS required
FROM deployment_revision_resource_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.deployment_revision_id = @revision_id
ORDER BY t.rank;

-- name: ListRevisionMounts :many
SELECT m.deployment_revision_id, m.vfolder_id, m.mount_destination, m.mount_permission, m.subpath
FROM deployment_revision_mounts m
WHERE m.deployment_revision_id = ANY(@revision_ids::uuid[])
ORDER BY m.deployment_revision_id, m.id;

-- name: ListRevisionPresetValuesOf :many
SELECT v.deployment_revision_id, v.runtime_variant_preset_id, v.preset_target, v.value_type, v.key, v.value
FROM deployment_revision_runtime_variant_preset_values v
WHERE v.deployment_revision_id = ANY(@revision_ids::uuid[])
ORDER BY v.deployment_revision_id, v.id;

-- name: InsertRevisionPort :exec
INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
VALUES (@revision_id, @position, @port, @protocol);

-- name: ListRevisionPorts :many
SELECT p.deployment_revision_id, p.port, p.protocol
FROM deployment_revision_ports p
WHERE p.deployment_revision_id = ANY(@revision_ids::uuid[])
ORDER BY p.deployment_revision_id, p.position;

-- name: ListRevisionModels :many
-- Whether each revision names a model, for the route rules.
SELECT v.id, (v.runtime_variant_id IS NOT NULL)::boolean AS names_model
FROM deployment_revisions v
WHERE v.id = ANY(@revision_ids::uuid[]);

-- name: ListRevisionModelValues :many
-- The model revision each deployment revision of a model deployment was made from, with the
-- values the deployment API answers for it.
SELECT m.id, m.deployment_revision_id::uuid AS deployment_revision_id, m.runtime_variant_id, m.model_vfolder_id,
    m.model_mount_destination, m.model_mount_subpath, m.model_mount_permission, m.model_definition_path,
    m.model_definition_override, m.revision_preset_id
FROM model_revisions m
WHERE m.deployment_revision_id = ANY(@revision_ids::uuid[]);

-- name: RevisionOwners :many
SELECT v.id, v.deployment_id
FROM deployment_revisions v
WHERE v.id = ANY(@ids::uuid[]);

-- name: RevisionBelongsTo :one
SELECT EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.id = @id AND v.deployment_id = @deployment_id) AS belongs;

-- name: ActiveReplicaGroupOf :one
-- The primary group of the deployment, for the check that a revision is not the current one with no deployment under way.
SELECT g.current_revision_id, d.target_replica_group_id, d.state, d.target_revision_id
FROM deployments d
LEFT JOIN replica_groups g ON g.id = d.primary_replica_group_id
WHERE d.id = @id;

-- name: InsertAccessToken :one
INSERT INTO deployment_access_tokens (id, deployment_id, token_hash, expires_at)
VALUES (@id, @deployment_id, @token_hash, sqlc.narg(expires_at)::timestamptz)
RETURNING id, deployment_id, expires_at, created_at;

-- name: GetAccessToken :one
SELECT t.id, t.deployment_id, t.expires_at, t.created_at
FROM deployment_access_tokens t
WHERE t.id = @id;

-- name: DeleteAccessToken :one
DELETE FROM deployment_access_tokens
WHERE id = @id
RETURNING id, deployment_id, expires_at, created_at;

-- name: AccessTokenOwners :many
SELECT t.id, t.deployment_id
FROM deployment_access_tokens t
WHERE t.id = ANY(@ids::uuid[]);

-- name: PreparedRule :one
-- The target type of a metric preset, for the check that an auto scaling rule names a session preset.
SELECT p.target_type
FROM metric_presets p
WHERE p.id = @id;

-- name: InsertAutoScalingRule :one
INSERT INTO deployment_auto_scaling_rules (deployment_id, metric_preset_id, step_size, cooldown_seconds, min_threshold,
    max_threshold, min_replicas, max_replicas)
VALUES (@deployment_id, @metric_preset_id, @step_size, @cooldown_seconds, sqlc.narg(min_threshold)::numeric,
    sqlc.narg(max_threshold)::numeric, sqlc.narg(min_replicas)::int, sqlc.narg(max_replicas)::int)
RETURNING id;

-- name: GetAutoScalingRule :one
SELECT r.id, r.deployment_id, r.min_threshold, r.max_threshold, r.step_size, r.cooldown_seconds, r.min_replicas,
    r.max_replicas, r.metric_preset_id, r.created_at, r.updated_at, r.last_triggered_at
FROM deployment_auto_scaling_rules r
WHERE r.id = @id;

-- name: LockAutoScalingRule :one
SELECT r.id, r.deployment_id, r.min_threshold, r.max_threshold, r.step_size, r.cooldown_seconds, r.min_replicas,
    r.max_replicas, r.metric_preset_id, r.created_at, r.updated_at, r.last_triggered_at
FROM deployment_auto_scaling_rules r
WHERE r.id = @id
FOR UPDATE;

-- name: UpdateAutoScalingRule :exec
UPDATE deployment_auto_scaling_rules
SET metric_preset_id = @metric_preset_id,
    step_size = @step_size,
    cooldown_seconds = @cooldown_seconds,
    min_threshold = sqlc.narg(min_threshold)::numeric,
    max_threshold = sqlc.narg(max_threshold)::numeric,
    min_replicas = sqlc.narg(min_replicas)::int,
    max_replicas = sqlc.narg(max_replicas)::int,
    updated_at = now()
WHERE id = @id;

-- name: DeleteAutoScalingRule :one
DELETE FROM deployment_auto_scaling_rules
WHERE id = @id
RETURNING id, deployment_id, min_threshold, max_threshold, step_size, cooldown_seconds, min_replicas, max_replicas,
    metric_preset_id, created_at, updated_at, last_triggered_at;

-- name: ClearDesiredReplicaCountWithoutRules :execrows
-- Deleting the last rule of a deployment returns the replica count to the one the user set.
UPDATE deployments d
SET desired_replica_count = NULL, updated_at = now()
WHERE d.id = @id AND d.desired_replica_count IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM deployment_auto_scaling_rules r WHERE r.deployment_id = d.id);

-- name: AutoScalingRuleOwners :many
SELECT r.id, r.deployment_id
FROM deployment_auto_scaling_rules r
WHERE r.id = ANY(@ids::uuid[]);

-- name: DeploymentIsUpdatable :one
-- Whether the deployment exists and its termination is not requested.
SELECT d.desired_state <> 'terminated' AS updatable
FROM deployments d
WHERE d.id = @id
FOR SHARE;

-- name: AgentExists :one
SELECT a.resource_group_id
FROM agents a
WHERE a.id = @id;

-- name: DeploymentResourceGroup :one
SELECT d.resource_group_id, d.desired_state
FROM deployments d
WHERE d.id = @id
FOR SHARE;

-- name: InsertDeploymentAgent :execrows
INSERT INTO agent_deployment_relations (deployment_id, agent_id)
VALUES (@deployment_id, @agent_id)
ON CONFLICT DO NOTHING;

-- name: DeleteDeploymentAgent :execrows
DELETE FROM agent_deployment_relations
WHERE deployment_id = @deployment_id AND agent_id = @agent_id;

-- name: GetReplicaGroup :one
SELECT g.id, g.deployment_id, g.current_revision_id, g.target_revision_id, g.desired_current_replica_count,
    g.desired_target_replica_count, g.traffic_weight, g.session_group_id, g.state, g.created_at, g.updated_at
FROM replica_groups g
WHERE g.id = @id;

-- name: ReplicaGroupOwners :many
SELECT g.id, g.deployment_id
FROM replica_groups g
WHERE g.id = ANY(@ids::uuid[]);

-- name: LockReplicaGroupForWeight :one
-- The target group of the deployment with its strategy: only the target group of a deployment under way is promoted by hand.
SELECT g.id, g.state, g.traffic_weight, d.strategy, d.strategy_settings, d.target_replica_group_id, d.primary_replica_group_id, d.desired_state
FROM replica_groups g
JOIN deployments d ON d.id = g.deployment_id
WHERE g.id = @id
FOR UPDATE OF g, d;

-- name: SetGroupWeight :execrows
-- A group that has the weight already is not written.
UPDATE replica_groups
SET traffic_weight = @weight::int, traffic_weight_changed_at = now(), updated_at = now()
WHERE id = @id AND traffic_weight <> @weight::int;

-- name: GetReplica :one
SELECT r.id, r.deployment_id, r.replica_group_id, r.revision_id, r.state, r.traffic, r.created_at, r.updated_at
FROM replicas r
WHERE r.id = @id;

-- name: ReplicaOwners :many
SELECT r.id, r.deployment_id
FROM replicas r
WHERE r.id = ANY(@ids::uuid[]);

-- name: ReplicaSessions :many
-- The session of each replica, the one whose replica_id names it.
SELECT s.replica_id, s.id
FROM sessions s
WHERE s.replica_id = ANY(@replica_ids::uuid[]);

-- name: ReplicaHealthStates :many
-- A replica has one health check row: the row of a second check would give the replica more than one state.
SELECT o.target_id, o.observed_state
FROM runtime_objects o
WHERE o.external_kind = 'health_check' /* deployment.HealthCheckObjectKind */ AND o.target_type = 'replica' AND o.target_id = ANY(@replica_ids::uuid[]);

-- name: LinkedAgentPairs :many
-- The links of the deployments and the agents: a superset of the pairs asked, which the caller narrows.
SELECT l.deployment_id, l.agent_id
FROM agent_deployment_relations l
WHERE l.deployment_id = ANY(@deployment_ids::uuid[]) AND l.agent_id = ANY(@agent_ids::uuid[]);

-- name: GetRuntimeVariantDefinition :one
SELECT name, default_model_definition, reads_vfolder_config_files, metrics_port, metrics_path
FROM runtime_variants
WHERE id = @id;

-- name: GetModelFolder :one
-- Where the files of a vfolder are and whether they can be read. A vfolder on a deleted volume has an empty volume name.
SELECT f.quota_scope_id, COALESCE(f.relative_path, '')::text AS relative_path, COALESCE(sv.name, '')::text AS volume_name,
    (f.state = 'ready')::boolean AS ready, (f.unmanaged_path IS NOT NULL)::boolean AS unmanaged
FROM vfolders f
LEFT JOIN storage_volumes sv ON sv.id = f.storage_volume_id AND sv.state <> 'deleted'
WHERE f.id = @id;

-- name: InsertModelDeployment :one
INSERT INTO model_deployments (id) VALUES (@id) RETURNING id, created_at;

-- name: InsertModelRevision :one
INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, image_id, cluster_mode, cluster_size,
    resource_opts, environ, model_vfolder_id, model_mount_destination, model_mount_subpath, model_mount_permission,
    runtime_variant_id, model_definition_path, model_definition_override, revision_preset_id, device_model_id,
    recipe_revision_id, recipe_configuration_id, recipe_changed_fields, cuda_devices)
VALUES (@model_deployment_id, @revision_number, @deployment_revision_id, @image_id, @cluster_mode, @cluster_size,
    @resource_opts::jsonb, @environ::jsonb, @model_vfolder_id, @model_mount_destination, @model_mount_subpath,
    @model_mount_permission, @runtime_variant_id, @model_definition_path, sqlc.narg(model_definition_override)::jsonb,
    @revision_preset_id, sqlc.narg(device_model_id),
    sqlc.narg(recipe_revision_id), sqlc.narg(recipe_configuration_id), @recipe_changed_fields::text[], @cuda_devices)
RETURNING id;

-- name: InsertModelRevisionSlot :exec
INSERT INTO model_revision_resource_slots (model_revision_id, resource_slot_type_id, quantity)
VALUES (@revision_id, @resource_slot_type_id, @quantity);

-- name: InsertModelRevisionMount :exec
INSERT INTO model_revision_mounts (model_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
VALUES (@revision_id, @vfolder_id, @mount_destination, @mount_permission, @subpath);

-- name: InsertModelRevisionPresetValue :exec
INSERT INTO model_revision_preset_values (model_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
VALUES (@revision_id, @runtime_variant_preset_id, @preset_target, @value_type, @key, @value);

-- name: GetModelDeployments :many
-- The current revision is the model revision the current deployment revision of the primary replica group was
-- made from.
SELECT m.id, m.created_at, d.desired_state, r.id AS current_revision_id
FROM model_deployments m
JOIN deployments d ON d.id = m.id
LEFT JOIN replica_groups g ON g.id = d.primary_replica_group_id
LEFT JOIN model_revisions r ON r.model_deployment_id = m.id AND r.deployment_revision_id = g.current_revision_id
WHERE m.id = ANY(@ids::uuid[]);

-- name: ModelRevisionOwners :many
SELECT id, model_deployment_id FROM model_revisions WHERE id = ANY(@ids::uuid[]);

-- name: ListModelRevisionSlots :many
SELECT s.model_revision_id, s.resource_slot_type_id, s.quantity::text AS quantity
FROM model_revision_resource_slots s
WHERE s.model_revision_id = ANY(@revision_ids::uuid[])
ORDER BY s.model_revision_id, s.resource_slot_type_id;

-- name: ListModelRevisionMounts :many
SELECT m.model_revision_id, m.vfolder_id, m.mount_destination, m.mount_permission, m.subpath
FROM model_revision_mounts m
WHERE m.model_revision_id = ANY(@revision_ids::uuid[])
ORDER BY m.model_revision_id, m.id;

-- name: ListModelRevisionPresetValues :many
SELECT v.model_revision_id, v.runtime_variant_preset_id, v.preset_target, v.value_type, v.key, v.value
FROM model_revision_preset_values v
WHERE v.model_revision_id = ANY(@revision_ids::uuid[])
ORDER BY v.model_revision_id, v.id;

-- name: HasModelColumnRevision :one
-- Whether a revision of the deployment has a model column: a model deployment that is not migrated yet.
SELECT EXISTS (
    SELECT 1 FROM deployment_revisions v
    WHERE v.deployment_id = @deployment_id
        AND (v.runtime_variant_id IS NOT NULL OR v.model_vfolder_id IS NOT NULL OR v.model_definition IS NOT NULL)
) AS found;

-- name: NextModelRevisionNumber :one
-- The caller holds the lock of the deployment of the model deployment.
SELECT COALESCE(MAX(v.revision_number), 0)::int + 1 AS revision_number
FROM model_revisions v
WHERE v.model_deployment_id = @model_deployment_id;

-- name: GetModelRevisionTarget :one
SELECT v.deployment_revision_id
FROM model_revisions v
WHERE v.id = @id AND v.model_deployment_id = @model_deployment_id;

-- name: LockModelDeployment :one
-- The deployment row of the model deployment is held until the end of the transaction.
SELECT d.state
FROM model_deployments m
JOIN deployments d ON d.id = m.id
WHERE m.id = @id
FOR UPDATE OF d;

-- name: ListReplicaGroupSessionGroups :many
SELECT g.session_group_id
FROM replica_groups g
WHERE g.deployment_id = @deployment_id;

-- name: DeleteDeployment :execrows
-- The revisions, the replica groups, the replicas and the model deployment go with the row.
DELETE FROM deployments WHERE id = @id;

-- name: DeleteSessionGroups :exec
DELETE FROM session_groups WHERE id = ANY(@ids::uuid[]);

-- name: InsertDeploymentGroup :one
INSERT INTO deployment_groups (project_id, owner_id, creator_id, name, state, dependency_timeout_seconds)
VALUES (@project_id, @owner_id, @creator_id, @name, 'creating', @dependency_timeout_seconds)
RETURNING id, desired_state, state;

-- name: GetDeploymentGroups :many
SELECT id, project_id, owner_id, creator_id, name, state, desired_state, dependency_timeout_seconds,
    state_changed_at, created_at, updated_at, terminated_at
FROM deployment_groups
WHERE id = ANY(@ids::uuid[]);

-- name: LockDeploymentGroup :one
SELECT project_id, state, desired_state
FROM deployment_groups
WHERE id = @id
FOR UPDATE;

-- name: InsertDeploymentGroupComponent :one
INSERT INTO deployment_group_components (deployment_group_id, name, kind, deployment_id, spec, state)
VALUES (@deployment_group_id, @name, @kind, @deployment_id, @spec::jsonb, 'waiting')
RETURNING id;

-- name: InsertDeploymentGroupDependency :exec
INSERT INTO deployment_group_dependencies (component_id, depends_on_component_id)
VALUES (@component_id, @depends_on_component_id);

-- name: ListDeploymentGroupComponents :many
-- deployed is whether the deployment of the component exists.
SELECT c.id, c.deployment_group_id, c.name, c.kind, c.state, c.deployment_id, c.created_at,
    EXISTS (SELECT 1 FROM deployments d WHERE d.id = c.deployment_id) AS deployed
FROM deployment_group_components c
WHERE c.deployment_group_id = ANY(@ids::uuid[])
ORDER BY c.deployment_group_id, c.id;

-- name: ListDeploymentGroupDependencies :many
SELECT d.component_id, t.name AS depends_on
FROM deployment_group_components c
JOIN deployment_group_dependencies d ON d.component_id = c.id
JOIN deployment_group_components t ON t.id = d.depends_on_component_id
WHERE c.deployment_group_id = ANY(@ids::uuid[])
ORDER BY d.component_id, d.id;

-- name: ListDeploymentGroupSpecs :many
SELECT id, name, spec
FROM deployment_group_components
WHERE deployment_group_id = @deployment_group_id;

-- name: TouchDeploymentGroup :exec
UPDATE deployment_groups SET updated_at = now() WHERE id = @id;

-- name: TerminateDeploymentGroup :execrows
UPDATE deployment_groups
SET desired_state = 'terminated', updated_at = now()
WHERE id = @id AND desired_state <> 'terminated';

-- name: DeleteDeploymentGroup :execrows
-- The components, their dependencies and the access tokens the group issued go with the row.
DELETE FROM deployment_groups WHERE id = @id;

-- name: DeploymentGroupComponentHasDependents :one
SELECT EXISTS (SELECT 1 FROM deployment_group_dependencies WHERE depends_on_component_id = @id) AS found;

-- name: DeleteDeploymentGroupComponentTokens :exec
-- The access tokens issued to a component for the ones it depends on.
DELETE FROM deployment_access_tokens
WHERE id IN (SELECT d.access_token_id FROM deployment_group_dependencies d WHERE d.component_id = @component_id);

-- name: DeleteDeploymentGroupComponent :exec
DELETE FROM deployment_group_components WHERE id = @id;

-- name: TerminateDeploymentGroupComponent :exec
UPDATE deployment_group_components SET state = 'terminating', state_changed_at = now() WHERE id = @id;

-- name: DeploymentInDeploymentGroup :one
-- Whether the deployment is the one of a component of a group that is not terminated.
SELECT EXISTS (
    SELECT 1
    FROM deployment_group_components c
    JOIN deployment_groups g ON g.id = c.deployment_group_id
    WHERE c.deployment_id = @deployment_id AND g.state <> 'terminated'
) AS found;

-- name: AccessTokenIssuedByGroup :one
SELECT EXISTS (SELECT 1 FROM deployment_access_tokens WHERE id = @id AND deployment_group_id IS NOT NULL) AS found;

-- name: LockStartRecipe :one
-- Holds the recipe a revision starts from, so that no delete or purge of it commits before the
-- revision, and reads whether it is deleted. No row is a purged recipe.
SELECT r.deleted_at
FROM recipes r
JOIN recipe_revisions v ON v.recipe_id = r.id
JOIN recipe_configurations c ON c.revision_id = v.id
WHERE r.id = @id AND v.id = @revision_id AND c.id = @configuration_id
FOR SHARE OF r;
