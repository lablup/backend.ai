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
