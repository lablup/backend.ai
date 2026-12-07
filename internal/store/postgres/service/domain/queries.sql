-- name: CreateDomain :one
INSERT INTO domains (name, description, is_default, state)
VALUES (@name, sqlc.narg(description), false, @state)
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: GetDomain :one
SELECT id, name, description, is_default, desired_state, state, created_at, updated_at
FROM domains
WHERE id = @id;

-- name: UpdateDomain :one
UPDATE domains
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::varchar, description)
    END,
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: SoftDeleteDomain :one
UPDATE domains
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready' AND desired_state IS NULL
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: RestoreDomain :one
UPDATE domains
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: RequestPurgeDomain :one
UPDATE domains
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND state = 'deleted' AND desired_state IS NULL
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: LookupDomain :one
SELECT id
FROM domains
WHERE name = @name;

-- name: LookupDomains :many
SELECT id, name
FROM domains
WHERE name = ANY(@names::varchar[]);
