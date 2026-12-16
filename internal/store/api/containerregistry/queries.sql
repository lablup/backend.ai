-- name: CreateContainerRegistry :one
INSERT INTO container_registries (registry_name, url, type, settings, ssl_verify)
VALUES (@registry_name, @url, @type, @settings::jsonb, @ssl_verify)
RETURNING id, registry_name, url, ssl_verify, type, settings, desired_state, state, created_at, updated_at;

-- name: GetContainerRegistry :one
SELECT id, registry_name, url, ssl_verify, type, settings, desired_state, state, created_at, updated_at
FROM container_registries
WHERE id = @id;

-- name: UpdateContainerRegistry :one
UPDATE container_registries
SET registry_name = COALESCE(sqlc.narg(registry_name)::varchar, registry_name),
    url = COALESCE(sqlc.narg(url)::varchar, url),
    ssl_verify = COALESCE(sqlc.narg(ssl_verify)::boolean, ssl_verify),
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, registry_name, url, ssl_verify, type, settings, desired_state, state, created_at, updated_at;

-- name: RequestPurgeContainerRegistry :one
UPDATE container_registries
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state = 'ready'
RETURNING id, registry_name, url, ssl_verify, type, settings, desired_state, state, created_at, updated_at;
