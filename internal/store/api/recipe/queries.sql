-- name: CreateRecipe :one
INSERT INTO recipes (name, description, kind, scope_type, project_id, user_id, creator_id)
VALUES (@name, sqlc.narg(description), @kind, @scope_type, sqlc.narg(project_id), sqlc.narg(user_id), @creator_id)
RETURNING id;

-- name: CreateRevision :one
INSERT INTO recipe_revisions (recipe_id, number, common_settings, inputs)
VALUES (@recipe_id, @number, @common_settings, @inputs)
RETURNING id;

-- name: SetCurrentRevision :exec
UPDATE recipes SET current_revision_id = @revision_id, updated_at = now() WHERE id = @id;

-- name: CreateConfiguration :one
INSERT INTO recipe_configurations (revision_id, name, rank, settings, device_condition, min_device_memory)
VALUES (@revision_id, @name, @rank, @settings, @device_condition, sqlc.narg(min_device_memory))
RETURNING id;

-- name: CreateDeviceSupport :exec
INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id)
VALUES (@revision_id, @configuration_id, sqlc.narg(device_model_id));

-- name: CreateUnsupportedDevice :exec
INSERT INTO recipe_device_supports (revision_id, device_model_id, status, reason)
VALUES (@revision_id, @device_model_id, 'unsupported', @reason);

-- name: CreateReference :exec
INSERT INTO recipe_references (revision_id, configuration_id, location, kind, image_id, runtime_variant_id,
    runtime_variant_preset_id, vfolder_id, ingress_gateway_group_id)
VALUES (@revision_id, sqlc.narg(configuration_id), @location, @kind, sqlc.narg(image_id), sqlc.narg(runtime_variant_id),
    sqlc.narg(runtime_variant_preset_id), sqlc.narg(vfolder_id), sqlc.narg(ingress_gateway_group_id));

-- The user that creates is held before the scope: a purge of that user locks the user and
-- then writes its personal project.

-- name: LockRecipeCreator :one
SELECT id FROM users WHERE id = @id FOR KEY SHARE;

-- The row of the scope is held to the end of the create, so that its soft delete waits for
-- the recipe, or the create reads the state the soft delete wrote.

-- name: GetRecipeProjectState :one
SELECT state FROM projects WHERE id = @id FOR SHARE;

-- name: GetRecipeUserState :one
SELECT state FROM users WHERE id = @id FOR SHARE;

-- The rows a create refers to are locked in the order of their ids before they are written,
-- as the writes that lock several of them take them.

-- The users an added revision keeps as the verifiers of a device.

-- name: LockRecipeUsers :many
SELECT id FROM users WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockRecipeImages :many
SELECT id FROM images WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockRecipeRuntimeVariants :many
SELECT id FROM runtime_variants WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockRecipeRuntimeVariantPresets :many
SELECT id FROM runtime_variant_presets WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockRecipeVFolders :many
SELECT id FROM vfolders WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: ListSuggestionVFolders :many
SELECT id, state FROM vfolders WHERE id = ANY(@ids::uuid[]);

-- name: ListSuggestionPresetVariants :many
SELECT id, runtime_variant_id, preset_target, value_type, key FROM runtime_variant_presets WHERE id = ANY(@ids::uuid[]);

-- name: ListSuggestionRuntimeVariants :many
SELECT id, name, default_model_definition, reads_vfolder_config_files, metrics_port, metrics_path
FROM runtime_variants
WHERE id = ANY(@ids::uuid[]);

-- name: LockRecipeIngressGatewayGroups :many
SELECT id FROM ingress_gateway_groups WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockRecipeDeviceModels :many
SELECT id FROM device_models WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: GetRecipes :many
SELECT r.id, r.name, r.description, r.kind, r.scope_type, r.project_id, r.user_id, r.creator_id, r.state,
    r.created_at, r.updated_at, r.deleted_at,
    v.id AS revision_id, v.number, v.common_settings, v.inputs, v.created_at AS revision_created_at
FROM recipes r
JOIN recipe_revisions v ON v.id = r.current_revision_id
WHERE r.id = ANY(@ids::uuid[]);

-- name: ListConfigurations :many
SELECT id, revision_id, name, rank, settings, device_condition, min_device_memory
FROM recipe_configurations
WHERE revision_id = ANY(@ids::uuid[])
ORDER BY revision_id, rank;

-- name: ListDeviceSupports :many
SELECT id, revision_id, configuration_id, device_model_id, status, reason, verified_by, verified_at
FROM recipe_device_supports
WHERE revision_id = ANY(@ids::uuid[])
ORDER BY revision_id, device_model_id, id;

-- name: ListReferences :many
SELECT revision_id, configuration_id, location, kind, image_id, runtime_variant_id, runtime_variant_preset_id, vfolder_id, ingress_gateway_group_id
FROM recipe_references
WHERE revision_id = ANY(@ids::uuid[])
ORDER BY revision_id, location;

-- name: RecipeRevisionOwners :many
SELECT id, recipe_id FROM recipe_revisions WHERE id = ANY(@ids::uuid[]);

-- name: RecipeConfigurationRevisions :many
SELECT c.id, v.id AS revision_id, v.recipe_id
FROM recipe_configurations c
JOIN recipe_revisions v ON v.id = c.revision_id
WHERE c.id = ANY(@ids::uuid[]);

-- name: RecipeDeviceSupportRevisions :many
SELECT s.id, v.id AS revision_id, v.recipe_id
FROM recipe_device_supports s
JOIN recipe_revisions v ON v.id = s.revision_id
WHERE s.id = ANY(@ids::uuid[]);

-- The kind and the scope of a recipe do not change, so they are read before the write.

-- name: GetRecipeShape :one
SELECT kind, scope_type FROM recipes WHERE id = @id;

-- The writes of the revisions of one recipe take turns on its row, so that the numbers
-- neither repeat nor skip and a soft delete waits.

-- name: LockRecipeForRevision :one
SELECT kind, state, current_revision_id FROM recipes WHERE id = @id FOR NO KEY UPDATE;

-- name: GetLatestRevision :one
SELECT id, number FROM recipe_revisions WHERE recipe_id = @recipe_id ORDER BY number DESC LIMIT 1;

-- name: RevisionOfRecipe :one
SELECT id FROM recipe_revisions WHERE id = @id AND recipe_id = @recipe_id;

-- A status kept from the revision before. A generic configuration gets its rows only here
-- and when a device is marked.

-- name: InheritDeviceSupport :exec
INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id, status, verified_by, verified_at)
VALUES (@revision_id, @configuration_id, sqlc.narg(device_model_id), @status, sqlc.narg(verified_by), sqlc.narg(verified_at))
ON CONFLICT (configuration_id, device_model_id) WHERE configuration_id IS NOT NULL
DO UPDATE SET status = excluded.status, verified_by = excluded.verified_by, verified_at = excluded.verified_at;

-- name: ListRevisions :many
SELECT id, recipe_id, number, common_settings, inputs, created_at
FROM recipe_revisions
WHERE id = ANY(@ids::uuid[]);

-- A verification holds the recipe to its end, so that the current revision and the state stay
-- as it read them.

-- name: LockRecipe :one
SELECT id FROM recipes WHERE id = @id FOR NO KEY UPDATE;

-- name: GetConfigurationOfRecipe :one
SELECT c.id FROM recipe_configurations c
JOIN recipe_revisions v ON v.id = c.revision_id
WHERE c.id = @id AND v.recipe_id = @recipe_id;

-- name: LockRecipeDeviceMemory :one
SELECT trunc(memory)::bigint AS memory FROM device_models WHERE id = @id FOR KEY SHARE;

-- name: VerifyDeviceSupport :exec
UPDATE recipe_device_supports SET status = 'verified', verified_by = @verified_by, verified_at = now() WHERE id = @id;

-- name: CreateVerifiedDeviceSupport :exec
INSERT INTO recipe_device_supports (revision_id, configuration_id, device_model_id, status, verified_by, verified_at)
VALUES (@revision_id, @configuration_id, @device_model_id, 'verified', @verified_by, now());

-- name: UnverifyDeviceSupport :exec
UPDATE recipe_device_supports SET status = 'unverified', verified_by = NULL, verified_at = NULL WHERE id = @id;

-- name: TouchRecipe :exec
UPDATE recipes SET updated_at = now() WHERE id = @id;

-- The reads of the suggestions. Each runs once whatever the number of resource groups and
-- configurations.

-- name: GetRecipeRevision :one
-- The recipe with the revision named, in the columns of GetRecipes.
SELECT r.id, r.name, r.description, r.kind, r.scope_type, r.project_id, r.user_id, r.creator_id, r.state,
    r.created_at, r.updated_at, r.deleted_at,
    v.id AS revision_id, v.number, v.common_settings, v.inputs, v.created_at AS revision_created_at
FROM recipes r
JOIN recipe_revisions v ON v.recipe_id = r.id
WHERE r.id = @id AND v.id = @revision_id;

-- name: GetSuggestionDeployment :one
SELECT d.project_id, d.resource_group_id, d.owner_id, d.desired_replica_count, d.desired_state,
    EXISTS (SELECT 1 FROM model_deployments m WHERE m.id = d.id) AS is_model
FROM deployments d
WHERE d.id = @id;

-- name: GetSuggestionOwners :one
-- The domain of the project, and the own session profile and resource policy of the project, the
-- user and the domain.
SELECT p.domain_id, p.state AS project_state, p.session_profile_id AS project_profile_id, p.resource_policy_id AS project_policy_id,
    u.session_profile_id AS user_profile_id, u.resource_policy_id AS user_policy_id,
    d.session_profile_id AS domain_profile_id, d.resource_policy_id AS domain_policy_id
FROM projects p
JOIN domains d ON d.id = p.domain_id
JOIN users u ON u.id = @user_id
WHERE p.id = @project_id;

-- name: ListSuggestionGroups :many
-- The resource groups a session of the user in the project may be created in, as
-- ListUsableResourceGroups of the session store. A resource group named by @only_group is that of a
-- deployment and is taken as it is.
SELECT rg.id, rg.name, rg.is_default, rg.session_profile_id, sp.cuda_share_unit_memory, rg.allowed_session_types
FROM resource_groups rg
LEFT JOIN scheduling_profiles sp ON sp.id = rg.scheduling_profile_id
WHERE CASE WHEN sqlc.narg(only_group)::uuid IS NOT NULL THEN rg.id = sqlc.narg(only_group)::uuid
    ELSE rg.is_active
        AND EXISTS (SELECT 1 FROM project_resource_group_relations pr
                    WHERE pr.resource_group_id = rg.id AND pr.project_id = @project_id)
        AND EXISTS (SELECT 1 FROM domain_resource_group_relations dr
                    WHERE dr.resource_group_id = rg.id AND dr.domain_id = @domain_id)
        AND EXISTS (SELECT 1 FROM entity_memberships em
                    JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project' AND pn.entity_id = @project_id
                    JOIN virtual_entities un ON un.id = em.member_entity_id AND un.entity_type = 'user' AND un.entity_id = @user_id)
    END
ORDER BY rg.name, rg.id;

-- name: ListSuggestionAssignments :many
-- The session profile and the resource policy the resource groups assign to the project, the
-- user and the domain.
SELECT 'project'::text AS scope, pa.resource_group_id, pa.session_profile_id, pa.resource_policy_id
FROM project_resource_group_assignments pa
WHERE pa.project_id = @project_id AND pa.resource_group_id = ANY(@group_ids::uuid[])
UNION ALL
SELECT 'user', ua.resource_group_id, ua.session_profile_id, ua.resource_policy_id
FROM user_resource_group_assignments ua
WHERE ua.user_id = @user_id AND ua.resource_group_id = ANY(@group_ids::uuid[])
UNION ALL
SELECT 'domain', da.resource_group_id, da.session_profile_id, da.resource_policy_id
FROM domain_resource_group_assignments da
WHERE da.domain_id = @domain_id AND da.resource_group_id = ANY(@group_ids::uuid[]);

-- name: ListSuggestionProfiles :many
SELECT id, kernel_image_id, cluster_mode, kernel_shared_memory FROM session_profiles WHERE id = ANY(@ids::uuid[]);

-- name: ListSuggestionProfileSlots :many
SELECT p.session_profile_id, t.slot_name, p.quantity::text AS quantity
FROM session_profile_kernel_slots p
JOIN resource_slot_types t ON t.id = p.resource_slot_type_id
WHERE p.session_profile_id = ANY(@ids::uuid[])
ORDER BY p.session_profile_id, t.slot_name;

-- name: ListSuggestionImages :many
-- service_ports is as GetCreateImage of the session store reads it.
SELECT id, state, architecture,
    COALESCE(CASE WHEN label_overrides ? @label::text THEN label_overrides ->> @label::text ELSE labels ->> @label::text END, '')::text AS service_ports
FROM images WHERE id = ANY(@ids::uuid[]);

-- name: ListSuggestionAgents :many
-- The agents of the groups. A session is placed on a placeable one, as ComputeAgents of the
-- session store; the devices of the others are still those of the group.
SELECT a.id, a.resource_group_id, a.architecture,
    (a.schedulable AND EXISTS (SELECT 1 FROM runtime_objects o
        WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'alive'))::boolean AS placeable
FROM agents a
WHERE a.resource_group_id = ANY(@group_ids::uuid[])
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
ORDER BY a.id;

-- name: ListSuggestionAgentResources :many
SELECT r.agent_id, t.slot_name, r.capacity::text AS capacity,
    (r.capacity - r.prereserved - r.reserved - r.used)::text AS free
FROM agent_resources r
JOIN resource_slot_types t ON t.id = r.resource_slot_type_id
WHERE r.agent_id = ANY(@agent_ids::uuid[]);

-- name: ListSuggestionDeviceModels :many
SELECT id, display_name FROM device_models WHERE id = ANY(@ids::uuid[]);

-- name: ListSuggestionSlotTypes :many
SELECT slot_name, required FROM resource_slot_types WHERE enabled ORDER BY rank, slot_name;

-- name: ListSuggestionPolicyLimits :many
-- One row for each total limit of each policy, and one with no slot for a policy with none. A
-- NULL quantity of the policy is no limit.
SELECT p.id AS policy_id, p.default_for_unspecified, p.max_concurrent_sessions, p.max_containers_per_session,
    COALESCE(t.slot_name, '')::text AS slot_name,
    trim_scale(COALESCE(s.quantity, 0))::text AS quantity, (s.quantity IS NOT NULL)::boolean AS limited
FROM resource_policies p
LEFT JOIN resource_policy_slots s ON s.resource_policy_id = p.id AND s.limit_type = 'total'
LEFT JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE p.id = ANY(@ids::uuid[]);

-- name: ListSuggestionOccupied :many
-- What the sessions of the user, the project and the domain occupy in each resource group, as
-- the scheduler counts it against a resource policy.
SELECT x.scope, s.resource_group_id, t.slot_name, trim_scale(sum(a.requested))::text AS quantity
FROM (
    SELECT 'user'::text AS scope, se.id FROM sessions se WHERE se.user_id = @user_id
    UNION ALL
    SELECT 'project', se.id FROM sessions se WHERE se.project_id = @project_id
    UNION ALL
    SELECT 'domain', se.id FROM sessions se JOIN projects p ON p.id = se.project_id WHERE p.domain_id = @domain_id
) x
JOIN sessions s ON s.id = x.id
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations a ON a.kernel_id = k.id AND a.freed_at IS NULL
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE s.state = ANY(@holding::text[])
GROUP BY x.scope, s.resource_group_id, t.slot_name;

-- name: ListSuggestionSessionCounts :many
-- The sessions of the user, the project and the domain that hold resources in each resource
-- group, as the scheduler counts them against max_concurrent_sessions.
SELECT x.scope, x.resource_group_id, count(*) AS sessions
FROM (
    SELECT 'user'::text AS scope, se.resource_group_id, se.state FROM sessions se WHERE se.user_id = @user_id
    UNION ALL
    SELECT 'project', se.resource_group_id, se.state FROM sessions se WHERE se.project_id = @project_id
    UNION ALL
    SELECT 'domain', se.resource_group_id, se.state FROM sessions se JOIN projects p ON p.id = se.project_id WHERE p.domain_id = @domain_id
) x
WHERE x.state = ANY(@holding::text[])
GROUP BY x.scope, x.resource_group_id;

-- name: LockRecipeForPurge :one
SELECT state FROM recipes WHERE id = @id FOR UPDATE;

-- name: GetRecipeState :one
SELECT state FROM recipes WHERE id = @id;

-- name: UpdateRecipe :one
UPDATE recipes
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE WHEN @clear_description::boolean THEN NULL ELSE COALESCE(sqlc.narg(description)::text, description) END,
    updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id;

-- name: SoftDeleteRecipe :one
UPDATE recipes SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id;

-- A restore holds the row of the scope before that of the recipe, as a create does, so that
-- the soft delete of the scope waits for it, or it reads the state the soft delete wrote. The
-- lock is shared, so restores do not wait for each other on a scope. A bulk restore takes the
-- scopes in the order of its recipes: one that deadlocks with a bulk write of the scopes runs
-- again from its start.

-- name: LockRestoreProject :many
SELECT p.id FROM projects p JOIN recipes r ON r.project_id = p.id WHERE r.id = @id FOR SHARE OF p;

-- name: LockRestoreUser :many
SELECT u.id FROM users u JOIN recipes r ON r.user_id = u.id WHERE r.id = @id FOR SHARE OF u;

-- name: RestoreRecipe :one
-- A recipe of a project or a user is restored while that one is ready.
UPDATE recipes SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE recipes.id = @id AND state = 'deleted'
  AND (recipes.project_id IS NULL OR EXISTS (SELECT 1 FROM projects p WHERE p.id = recipes.project_id AND p.state = 'ready'))
  AND (recipes.user_id IS NULL OR EXISTS (SELECT 1 FROM users u WHERE u.id = recipes.user_id AND u.state = 'ready'))
RETURNING id;

-- name: DeleteRecipe :execrows
DELETE FROM recipes WHERE id = @id AND state = 'deleted';
