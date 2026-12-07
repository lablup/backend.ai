-- name: CreateDomain :one
INSERT INTO domains (name, description, is_default, desired_state, state)
VALUES (@name, sqlc.narg(description), false, @desired_state, @state)
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: GetDomain :one
SELECT id, name, description, is_default, desired_state, state, created_at, updated_at
FROM domains
WHERE id = @id;

-- name: LockDomainDesiredState :one
SELECT desired_state
FROM domains
WHERE id = @id
FOR UPDATE;

-- name: UpdateDomain :one
UPDATE domains
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::varchar, description)
    END,
    updated_at = now()
WHERE id = @id AND desired_state <> 'purged'
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: SetDomainDesiredState :one
UPDATE domains
SET desired_state = @desired_state::varchar,
    deleted_at = CASE WHEN @desired_state::varchar = 'ready' THEN NULL ELSE COALESCE(deleted_at, now()) END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, is_default, desired_state, state, created_at, updated_at;

-- name: LookupDomain :one
SELECT id
FROM domains
WHERE name = @name;

-- name: LookupDomains :many
SELECT id, name
FROM domains
WHERE name = ANY(@names::varchar[]);
