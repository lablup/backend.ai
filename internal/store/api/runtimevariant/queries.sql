-- name: CreateRuntimeVariant :one
-- The model definition starts empty and the worker does not read the model folder: no call changes them.
INSERT INTO runtime_variants (name, description, reads_vfolder_config_files, default_model_definition, metrics_port, metrics_path)
VALUES (@name, sqlc.narg(description), false, '{}'::jsonb, sqlc.narg(metrics_port), sqlc.narg(metrics_path))
RETURNING id, name, description, reads_vfolder_config_files, default_model_definition, created_at, updated_at, metrics_port, metrics_path;

-- name: GetRuntimeVariant :one
SELECT id, name, description, reads_vfolder_config_files, default_model_definition, created_at, updated_at, metrics_port, metrics_path
FROM runtime_variants
WHERE id = @id;

-- name: LockRuntimeVariant :one
SELECT id, name, description, reads_vfolder_config_files, default_model_definition, created_at, updated_at, metrics_port, metrics_path
FROM runtime_variants
WHERE id = @id
FOR UPDATE;

-- name: UpdateRuntimeVariant :one
UPDATE runtime_variants
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    metrics_port = CASE WHEN @clear_metrics_endpoint::boolean THEN NULL ELSE COALESCE(sqlc.narg(metrics_port)::int, metrics_port) END,
    metrics_path = CASE WHEN @clear_metrics_endpoint::boolean THEN NULL ELSE COALESCE(sqlc.narg(metrics_path)::varchar, metrics_path) END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, reads_vfolder_config_files, default_model_definition, created_at, updated_at, metrics_port, metrics_path;

-- name: RuntimeVariantUsedByRevision :one
SELECT (EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.runtime_variant_id = @id)
    OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.runtime_variant_id = @id))::bool AS used;

-- name: DeleteRuntimeVariantPresetsOfVariant :many
DELETE FROM runtime_variant_presets
WHERE runtime_variant_id = @runtime_variant_id
RETURNING id;

-- name: DeleteDeploymentPresetsOfVariant :many
DELETE FROM deployment_revision_presets
WHERE runtime_variant_id = @runtime_variant_id
RETURNING id;

-- name: PurgeRuntimeVariant :execrows
DELETE FROM runtime_variants
WHERE id = @id;

-- name: CreateRuntimeVariantPreset :one
-- The rank is the largest rank of the runtime variant plus the step, and the step when it has no preset.
INSERT INTO runtime_variant_presets (
    runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option
)
VALUES (
    @runtime_variant_id, @name, sqlc.narg(description),
    (SELECT COALESCE(MAX(p.rank), 0) + @rank_step::integer FROM runtime_variant_presets AS p WHERE p.runtime_variant_id = @runtime_variant_id),
    @preset_target, @value_type, sqlc.narg(default_value), @key, @required,
    sqlc.narg(added_version), sqlc.narg(deprecated_version), sqlc.narg(category), sqlc.narg(display_name), sqlc.narg(ui_option)::jsonb
)
RETURNING id, runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option, created_at, updated_at;

-- name: GetRuntimeVariantPreset :one
SELECT id, runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option, created_at, updated_at
FROM runtime_variant_presets
WHERE id = @id;

-- name: LockRuntimeVariantPreset :one
SELECT id, runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option, created_at, updated_at
FROM runtime_variant_presets
WHERE id = @id
FOR UPDATE;

-- name: UpdateRuntimeVariantPreset :one
UPDATE runtime_variant_presets
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    rank = COALESCE(sqlc.narg(rank)::integer, rank),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    category = CASE
        WHEN @clear_category::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(category)::varchar, category)
    END,
    display_name = CASE
        WHEN @clear_display_name::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(display_name)::varchar, display_name)
    END,
    preset_target = COALESCE(sqlc.narg(preset_target)::varchar, preset_target),
    value_type = COALESCE(sqlc.narg(value_type)::varchar, value_type),
    default_value = CASE
        WHEN @clear_default_value::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(default_value)::varchar, default_value)
    END,
    key = COALESCE(sqlc.narg(key)::varchar, key),
    required = COALESCE(sqlc.narg(required)::boolean, required),
    added_version = CASE
        WHEN @clear_added_version::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(added_version)::text, added_version)
    END,
    deprecated_version = CASE
        WHEN @clear_deprecated_version::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(deprecated_version)::text, deprecated_version)
    END,
    ui_option = CASE
        WHEN @clear_ui_option::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(ui_option)::jsonb, ui_option)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option, created_at, updated_at;

-- name: PurgeRuntimeVariantPreset :execrows
DELETE FROM runtime_variant_presets
WHERE id = @id;

-- name: ListPresetsOfRuntimeVariants :many
SELECT id
FROM runtime_variant_presets
WHERE runtime_variant_id = ANY(@variant_ids::uuid[]);

-- name: LookupRuntimeVariantIDByName :many
SELECT id
FROM runtime_variants
WHERE name = @name;

-- name: ListExistingRuntimeVariantIDs :many
SELECT id
FROM runtime_variants
WHERE id = ANY(@variant_ids::uuid[]);

-- name: CreateRuntimeVariantSeed :one
INSERT INTO runtime_variants (id, name, description, reads_vfolder_config_files, default_model_definition)
VALUES (@id, @name, sqlc.narg(description), @reads_vfolder_config_files, @default_model_definition::jsonb)
RETURNING id, name, description, reads_vfolder_config_files, default_model_definition, created_at, updated_at, metrics_port, metrics_path;

-- name: LookupRuntimeVariantPresetIDByName :many
SELECT id
FROM runtime_variant_presets
WHERE runtime_variant_id = @runtime_variant_id AND name = @name;

-- name: CreateRuntimeVariantPresetSeed :one
INSERT INTO runtime_variant_presets (
    id, runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option
)
VALUES (
    @id, @runtime_variant_id, @name, sqlc.narg(description), @rank, @preset_target, @value_type, sqlc.narg(default_value),
    @key, @required, sqlc.narg(added_version), sqlc.narg(deprecated_version), sqlc.narg(category), sqlc.narg(display_name),
    sqlc.narg(ui_option)::jsonb
)
RETURNING id, runtime_variant_id, name, description, rank, preset_target, value_type, default_value, key, required,
    added_version, deprecated_version, category, display_name, ui_option, created_at, updated_at;
