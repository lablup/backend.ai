-- name: CreateDeploymentRevisionPreset :one
-- The rank is the largest rank of the runtime variant plus 100.
INSERT INTO deployment_revision_presets (
    runtime_variant_id, name, description, rank, image_id, model_definition, resource_opts, cluster_mode, cluster_size,
    startup_command, bootstrap_script, environ, ingress_frontends_specified, replica_count, revision_history_limit, strategy, strategy_settings
)
VALUES (
    @runtime_variant_id,
    @name,
    sqlc.narg(description),
    (COALESCE((SELECT max(p.rank) FROM deployment_revision_presets p WHERE p.runtime_variant_id = @runtime_variant_id), 0) + @rank_step::int)::int,
    @image_id,
    sqlc.narg(model_definition)::jsonb,
    COALESCE(sqlc.narg(resource_opts)::jsonb, '{}'::jsonb),
    COALESCE(sqlc.narg(cluster_mode)::varchar, 'single-node'),
    COALESCE(sqlc.narg(cluster_size)::int, 1),
    sqlc.narg(startup_command),
    sqlc.narg(bootstrap_script),
    COALESCE(sqlc.narg(environ)::jsonb, '{}'::jsonb),
    @ingress_frontends_specified::boolean,
    COALESCE(sqlc.narg(replica_count)::int, 1),
    sqlc.narg(revision_history_limit)::int,
    @strategy,
    @strategy_settings::jsonb
)
RETURNING id, runtime_variant_id, name, description, rank, image_id, cluster_mode, cluster_size, resource_opts, startup_command,
          bootstrap_script, environ, model_definition, ingress_frontends_specified, replica_count, revision_history_limit, strategy,
          strategy_settings, created_at, updated_at;

-- name: GetDeploymentRevisionPreset :one
SELECT id, runtime_variant_id, name, description, rank, image_id, cluster_mode, cluster_size, resource_opts, startup_command,
       bootstrap_script, environ, model_definition, ingress_frontends_specified, replica_count, revision_history_limit, strategy,
       strategy_settings, created_at, updated_at
FROM deployment_revision_presets
WHERE id = @id;

-- name: LockDeploymentRevisionPreset :one
SELECT id, runtime_variant_id, name, description, rank, image_id, cluster_mode, cluster_size, resource_opts, startup_command,
       bootstrap_script, environ, model_definition, ingress_frontends_specified, replica_count, revision_history_limit, strategy,
       strategy_settings, created_at, updated_at
FROM deployment_revision_presets
WHERE id = @id
FOR UPDATE;

-- name: UpdateDeploymentRevisionPreset :one
UPDATE deployment_revision_presets
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    rank = COALESCE(sqlc.narg(rank)::int, rank),
    description = CASE WHEN @clear_description::boolean THEN NULL ELSE COALESCE(sqlc.narg(description)::text, description) END,
    image_id = COALESCE(sqlc.narg(image_id)::uuid, image_id),
    cluster_mode = COALESCE(sqlc.narg(cluster_mode)::varchar, cluster_mode),
    cluster_size = COALESCE(sqlc.narg(cluster_size)::int, cluster_size),
    resource_opts = COALESCE(sqlc.narg(resource_opts)::jsonb, resource_opts),
    startup_command = CASE WHEN @clear_startup_command::boolean THEN NULL ELSE COALESCE(sqlc.narg(startup_command)::text, startup_command) END,
    bootstrap_script = CASE WHEN @clear_bootstrap_script::boolean THEN NULL ELSE COALESCE(sqlc.narg(bootstrap_script)::text, bootstrap_script) END,
    environ = COALESCE(sqlc.narg(environ)::jsonb, environ),
    model_definition = CASE WHEN @clear_model_definition::boolean THEN NULL ELSE COALESCE(sqlc.narg(model_definition)::jsonb, model_definition) END,
    ingress_frontends_specified = COALESCE(sqlc.narg(ingress_frontends_specified)::boolean, ingress_frontends_specified),
    replica_count = COALESCE(sqlc.narg(replica_count)::int, replica_count),
    revision_history_limit = CASE WHEN @clear_revision_history_limit::boolean THEN NULL ELSE COALESCE(sqlc.narg(revision_history_limit)::int, revision_history_limit) END,
    strategy = COALESCE(sqlc.narg(strategy)::varchar, strategy),
    strategy_settings = COALESCE(sqlc.narg(strategy_settings)::jsonb, strategy_settings),
    updated_at = now()
WHERE id = @id
RETURNING id, runtime_variant_id, name, description, rank, image_id, cluster_mode, cluster_size, resource_opts, startup_command,
          bootstrap_script, environ, model_definition, ingress_frontends_specified, replica_count, revision_history_limit, strategy,
          strategy_settings, created_at, updated_at;

-- name: DeleteDeploymentRevisionPreset :execrows
DELETE FROM deployment_revision_presets
WHERE id = @id;

-- name: ListDeploymentRevisionPresetSlots :many
-- The slots of presets, by slot type rank.
SELECT s.deployment_revision_preset_id AS preset_id, t.slot_name AS slot_name, s.quantity::text AS quantity
FROM deployment_revision_preset_resource_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.deployment_revision_preset_id = ANY(@ids::uuid[])
ORDER BY s.deployment_revision_preset_id, t.rank, t.slot_name;

-- name: ListDeploymentRevisionPresetValues :many
SELECT deployment_revision_preset_id AS preset_id, runtime_variant_preset_id, value
FROM deployment_revision_preset_values
WHERE deployment_revision_preset_id = ANY(@ids::uuid[])
ORDER BY deployment_revision_preset_id, runtime_variant_preset_id;

-- name: DeleteDeploymentRevisionPresetSlots :exec
DELETE FROM deployment_revision_preset_resource_slots
WHERE deployment_revision_preset_id = @preset_id;

-- name: CreateDeploymentRevisionPresetSlots :exec
INSERT INTO deployment_revision_preset_resource_slots (deployment_revision_preset_id, resource_slot_type_id, quantity)
SELECT @preset_id, (@slot_type_ids::uuid[])[i], (@quantities::numeric[])[i]
FROM generate_series(1, cardinality(@slot_type_ids::uuid[])) AS i;

-- name: DeleteDeploymentRevisionPresetValues :exec
DELETE FROM deployment_revision_preset_values
WHERE deployment_revision_preset_id = @preset_id;

-- name: CreateDeploymentRevisionPresetValues :exec
INSERT INTO deployment_revision_preset_values (deployment_revision_preset_id, runtime_variant_preset_id, value)
SELECT @preset_id, (@variant_preset_ids::uuid[])[i], (@values::text[])[i]
FROM generate_series(1, cardinality(@variant_preset_ids::uuid[])) AS i;

-- name: ListDeploymentRevisionPresetIngressFrontends :many
SELECT deployment_revision_preset_id AS preset_id, target_port, ingress_gateway_group_id
FROM deployment_revision_preset_ingress_frontends
WHERE deployment_revision_preset_id = ANY(@ids::uuid[])
ORDER BY deployment_revision_preset_id, position;

-- name: DeleteDeploymentRevisionPresetIngressFrontends :exec
DELETE FROM deployment_revision_preset_ingress_frontends
WHERE deployment_revision_preset_id = @preset_id;

-- name: CreateDeploymentRevisionPresetIngressFrontends :exec
-- A target port of 0 is stored as NULL.
INSERT INTO deployment_revision_preset_ingress_frontends (deployment_revision_preset_id, position, target_port, ingress_gateway_group_id)
SELECT @preset_id, i, NULLIF((@target_ports::int[])[i], 0), (@ingress_gateway_group_ids::uuid[])[i]
FROM generate_series(1, cardinality(@ingress_gateway_group_ids::uuid[])) AS i;

-- name: CountIngressGatewayGroups :one
SELECT count(*)
FROM ingress_gateway_groups
WHERE id = ANY(@ids::uuid[]);

-- name: ListResourceSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]) AND enabled;

-- name: ListRuntimeVariantPresetTypes :many
SELECT id, runtime_variant_id, value_type
FROM runtime_variant_presets
WHERE id = ANY(@ids::uuid[]);

-- name: CountModelCardRequirements :one
-- The requirements of a model card that ask for a quantity over 0.
SELECT count(*)
FROM model_card_resource_requirements
WHERE model_card_id = @model_card_id AND min_quantity > 0;

-- name: ListPresetsFittingModelCard :many
-- The presets whose slots meet every requirement of the model card that asks for a quantity over 0.
SELECT s.deployment_revision_preset_id
FROM model_card_resource_requirements r
JOIN deployment_revision_preset_resource_slots s
    ON s.resource_slot_type_id = r.resource_slot_type_id AND s.quantity >= r.min_quantity
WHERE r.model_card_id = @model_card_id AND r.min_quantity > 0
GROUP BY s.deployment_revision_preset_id
HAVING count(*) = (SELECT count(*) FROM model_card_resource_requirements c WHERE c.model_card_id = @model_card_id AND c.min_quantity > 0);
