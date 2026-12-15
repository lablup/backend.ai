-- name: CreateAppConfigDefinition :one
INSERT INTO app_config_definitions (name)
VALUES (@name)
RETURNING id, name, created_at, updated_at;

-- name: GetAppConfigDefinition :one
SELECT id, name, created_at, updated_at
FROM app_config_definitions
WHERE id = @id;

-- name: DeleteAppConfigFragmentsOfDefinition :many
DELETE FROM app_config_fragments
WHERE definition_id = @definition_id
RETURNING id;

-- name: DeleteAppConfigAllowListItemsOfDefinition :many
DELETE FROM app_config_allow_list
WHERE definition_id = @definition_id
RETURNING id;

-- name: DeleteAppConfigDefinition :execrows
DELETE FROM app_config_definitions
WHERE id = @id;

-- name: CreateAppConfigAllowListItem :one
INSERT INTO app_config_allow_list (definition_id, scope_type, rank)
VALUES (@definition_id, @scope_type, @rank)
RETURNING id, definition_id, scope_type, rank, created_at, updated_at;

-- name: GetAppConfigAllowListItem :one
SELECT id, definition_id, scope_type, rank, created_at, updated_at
FROM app_config_allow_list
WHERE id = @id;

-- name: UpdateAppConfigAllowListItem :one
UPDATE app_config_allow_list
SET rank = @rank, updated_at = now()
WHERE id = @id
RETURNING id, definition_id, scope_type, rank, created_at, updated_at;

-- name: DeleteAppConfigFragmentsOfAllowListItem :many
DELETE FROM app_config_fragments f
USING app_config_allow_list a
WHERE a.id = @id AND f.definition_id = a.definition_id AND f.scope_type = a.scope_type
RETURNING f.id;

-- name: DeleteAppConfigAllowListItem :execrows
DELETE FROM app_config_allow_list
WHERE id = @id;
