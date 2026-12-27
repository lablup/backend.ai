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
    runtime_variant_preset_id, vfolder_id)
VALUES (@revision_id, sqlc.narg(configuration_id), @location, @kind, sqlc.narg(image_id), sqlc.narg(runtime_variant_id),
    sqlc.narg(runtime_variant_preset_id), sqlc.narg(vfolder_id));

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
SELECT revision_id, configuration_id, location, kind, image_id, runtime_variant_id, runtime_variant_preset_id, vfolder_id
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
