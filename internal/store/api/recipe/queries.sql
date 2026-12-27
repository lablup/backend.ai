-- name: CreateRecipe :one
INSERT INTO recipes (name, description, kind, scope_type, project_id, user_id, creator_id)
VALUES (@name, sqlc.narg(description), @kind, @scope_type, sqlc.narg(project_id), sqlc.narg(user_id), @creator_id)
RETURNING id;

-- name: CreateRevision :one
INSERT INTO recipe_revisions (recipe_id, number, common_settings, inputs)
VALUES (@recipe_id, @number, @common_settings, @inputs)
RETURNING id;

-- name: SetCurrentRevision :exec
UPDATE recipes SET current_revision_id = @revision_id WHERE id = @id;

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
    runtime_variant_preset_id, vfolder_id)
VALUES (@revision_id, sqlc.narg(configuration_id), @location, @kind, sqlc.narg(image_id), sqlc.narg(runtime_variant_id),
    sqlc.narg(runtime_variant_preset_id), sqlc.narg(vfolder_id));

-- name: GetRecipeProjectState :one
SELECT state FROM projects WHERE id = @id;

-- name: GetRecipeUserState :one
SELECT state FROM users WHERE id = @id;

-- name: ListRecipes :many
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
SELECT revision_id, configuration_id, location, kind, image_id, runtime_variant_id, runtime_variant_preset_id, vfolder_id
FROM recipe_references
WHERE revision_id = ANY(@ids::uuid[])
ORDER BY revision_id, location;
