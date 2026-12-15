-- name: CreateLoginClientType :one
INSERT INTO login_client_types (name, description)
VALUES (@name, sqlc.narg(description))
RETURNING id, name, description, created_at, updated_at;

-- name: GetLoginClientType :one
SELECT id, name, description, created_at, updated_at
FROM login_client_types
WHERE id = @id;

-- name: LockLoginClientType :one
SELECT id, name, description, created_at, updated_at
FROM login_client_types
WHERE id = @id
FOR UPDATE;

-- name: UpdateLoginClientType :one
UPDATE login_client_types
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    description = CASE
        WHEN @clear_description::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(description)::text, description)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, description, created_at, updated_at;

-- name: PurgeLoginClientType :execrows
DELETE FROM login_client_types
WHERE id = @id;
