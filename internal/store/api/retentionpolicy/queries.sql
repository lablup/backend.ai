-- name: CreateRetentionPolicy :one
INSERT INTO retention_policies (category, retention_period, enabled)
VALUES (@category, make_interval(days => @retention_days::int), @enabled)
RETURNING id, category, retention_period, enabled, last_swept_at, created_at, updated_at;

-- name: GetRetentionPolicy :one
SELECT id, category, retention_period, enabled, last_swept_at, created_at, updated_at
FROM retention_policies
WHERE id = @id;

-- name: LockRetentionPolicy :one
SELECT id, category, retention_period, enabled, last_swept_at, created_at, updated_at
FROM retention_policies
WHERE id = @id
FOR UPDATE;

-- name: UpdateRetentionPolicy :one
UPDATE retention_policies
SET retention_period = COALESCE(make_interval(days => sqlc.narg(retention_days)::int), retention_period),
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled),
    updated_at = now()
WHERE id = @id
RETURNING id, category, retention_period, enabled, last_swept_at, created_at, updated_at;

-- name: PurgeRetentionPolicy :execrows
DELETE FROM retention_policies
WHERE id = @id;
