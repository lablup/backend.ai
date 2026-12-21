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

-- name: LockAppConfigDefinition :one
SELECT id, name, created_at, updated_at
FROM app_config_definitions
WHERE id = @id
FOR UPDATE;

-- name: GetAppConfigAllowListItem :one
SELECT id, definition_id, scope_type, rank, created_at, updated_at
FROM app_config_allow_list
WHERE id = @id;

-- name: LockAppConfigAllowListItem :one
SELECT id, definition_id, scope_type, rank, created_at, updated_at
FROM app_config_allow_list
WHERE id = @id
FOR UPDATE;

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

-- name: LookupAppConfigDefinitionIDByName :many
SELECT id
FROM app_config_definitions
WHERE name = @name;

-- name: AppConfigAllowListItemExists :one
SELECT EXISTS (
    SELECT 1 FROM app_config_allow_list
    WHERE definition_id = @definition_id AND scope_type = @scope_type
) AS found;

-- name: CreateAppConfigFragment :one
WITH created AS (
    INSERT INTO app_config_fragments (definition_id, scope_type, scope_id, settings)
    VALUES (@definition_id, @scope_type, sqlc.narg(scope_id)::uuid, @settings::jsonb)
    RETURNING id, definition_id, scope_type, scope_id, settings, created_at, updated_at
)
SELECT c.id, c.definition_id, d.name, c.scope_type, c.scope_id, c.settings, c.created_at, c.updated_at
FROM created c
JOIN app_config_definitions d ON d.id = c.definition_id;

-- name: GetAppConfigFragment :one
SELECT f.id, f.definition_id, d.name, f.scope_type, f.scope_id, f.settings, f.created_at, f.updated_at
FROM app_config_fragments f
JOIN app_config_definitions d ON d.id = f.definition_id
WHERE f.id = @id;

-- name: LockAppConfigFragment :one
SELECT f.id, f.definition_id, d.name, f.scope_type, f.scope_id, f.settings, f.created_at, f.updated_at
FROM app_config_fragments f
JOIN app_config_definitions d ON d.id = f.definition_id
WHERE f.id = @id
FOR UPDATE OF f;

-- name: UpdateAppConfigFragment :one
WITH updated AS (
    UPDATE app_config_fragments
    SET settings = CASE
            WHEN @replace::boolean THEN @settings::jsonb
            ELSE (settings || @set::jsonb) - @unset::text[]
        END,
        updated_at = now()
    WHERE app_config_fragments.id = @fragment_id
    RETURNING app_config_fragments.id, definition_id, scope_type, scope_id, settings, created_at, updated_at
)
SELECT u.id, u.definition_id, d.name, u.scope_type, u.scope_id, u.settings, u.created_at, u.updated_at
FROM updated u
JOIN app_config_definitions d ON d.id = u.definition_id;

-- name: DeleteAppConfigFragment :execrows
DELETE FROM app_config_fragments
WHERE id = @id;

-- name: ListAppConfigDefinitionIDs :many
SELECT id
FROM app_config_definitions
ORDER BY id;

-- name: NamesOfAppConfigDefinitions :many
SELECT id, name
FROM app_config_definitions
WHERE id = ANY(@ids::uuid[]);

-- name: ReadAppConfigFragmentsToMerge :many
SELECT d.name, f.settings
FROM app_config_fragments f
JOIN app_config_definitions d ON d.id = f.definition_id
JOIN app_config_allow_list a ON a.definition_id = f.definition_id AND a.scope_type = f.scope_type
WHERE d.name = ANY(@names::text[])
  AND ((f.scope_type = 'public' AND f.scope_id IS NULL)
    OR (f.scope_type = 'domain' AND f.scope_id = @domain_id::uuid)
    OR (f.scope_type = 'user' AND f.scope_id = @user_id::uuid))
ORDER BY d.name, a.rank, a.id;

-- name: ReadPublicAppConfigFragmentsToMerge :many
SELECT d.name, f.settings
FROM app_config_fragments f
JOIN app_config_definitions d ON d.id = f.definition_id
JOIN app_config_allow_list a ON a.definition_id = f.definition_id AND a.scope_type = f.scope_type
WHERE d.name = ANY(@names::text[])
  AND f.scope_type = 'public' AND f.scope_id IS NULL
ORDER BY d.name, a.rank, a.id;

-- name: LockAppConfigAllowListItemByDefinitionScope :one
SELECT id, definition_id, scope_type, rank, created_at, updated_at
FROM app_config_allow_list
WHERE definition_id = @definition_id AND scope_type = @scope_type
FOR UPDATE;
