-- name: GetUserToken :one
SELECT id, user_id, kind, name, expires_at, last_used_at, revoked_at, created_at
FROM user_tokens
WHERE id = @id;

-- name: LockUserToken :one
SELECT id, user_id, kind, name, expires_at, last_used_at, revoked_at, created_at
FROM user_tokens
WHERE id = @id
FOR UPDATE;

-- name: ListUserTokenOwners :many
SELECT t.id, t.user_id, u.role
FROM user_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.id = ANY(@ids::uuid[]);

-- name: RevokeUserToken :one
UPDATE user_tokens
SET revoked_at = now()
WHERE id = @id AND revoked_at IS NULL
RETURNING id, user_id, kind, name, expires_at, last_used_at, revoked_at, created_at;

-- name: LookupUserTokenCredential :many
SELECT t.id, t.user_id, t.kind, t.token_hash, t.expires_at, t.last_used_at, t.revoked_at,
       u.role, u.domain_id, (u.is_active AND u.state = 'ready') AS user_active
FROM user_tokens t
JOIN users u ON u.id = t.user_id
WHERE t.id = @id;

-- name: TouchUserToken :execrows
UPDATE user_tokens
SET last_used_at = now()
WHERE id = @id AND (last_used_at IS NULL OR last_used_at <= now() - sqlc.arg(min_interval)::interval);

-- NO KEY UPDATE blocks a delete and a change of the user, and does not block the foreign key
-- checks of the rows that refer to the user.
-- name: LockUserByEmail :one
SELECT id, is_active AND state = 'ready' AS user_active
FROM users
WHERE email = @email
FOR NO KEY UPDATE;

-- name: CreateUserToken :one
INSERT INTO user_tokens (user_id, kind, name, token_hash, expires_at)
VALUES (@user_id, @kind, @name, @token_hash, @expires_at)
RETURNING id, user_id, kind, name, expires_at, last_used_at, revoked_at, created_at;
