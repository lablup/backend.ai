-- name: ListLoginSessionOwners :many
SELECT id, user_id
FROM login_sessions
WHERE id = ANY(@ids::uuid[]);

-- name: GetLoginSession :one
SELECT id, user_id, login_client_type_id, status, last_accessed_at, invalidated_at, created_at
FROM login_sessions
WHERE id = @id;

-- name: LockLoginSession :one
SELECT id, user_id, login_client_type_id, status, last_accessed_at, invalidated_at, created_at
FROM login_sessions
WHERE id = @id
FOR UPDATE;

-- name: RevokeLoginSession :one
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE id = @id AND status = 'active'
RETURNING id, user_id, login_client_type_id, status, last_accessed_at, invalidated_at, created_at;

-- name: RevokeUserLoginSessions :many
UPDATE login_sessions
SET status = 'revoked', invalidated_at = now()
WHERE user_id = @user_id AND status = 'active'
RETURNING id, user_id, login_client_type_id, status, last_accessed_at, invalidated_at, created_at;

-- name: LockLoginSessionUser :one
SELECT domain_id
FROM users
WHERE id = @id
FOR SHARE;

-- name: InsertLoginHistory :exec
INSERT INTO login_history (user_id, domain_id, result, client_ip)
SELECT @user_id, @domain_id, @result, (sqlc.narg(client_ip)::text)::inet
FROM generate_series(1, @count::int);

-- name: ListLoginHistoryMaskingPolicies :many
SELECT target_type, mode, ipv4_prefix, ipv6_prefix
FROM client_ip_masking_policies
WHERE target_type IN ('default', 'login_history');
