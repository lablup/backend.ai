-- name: LockUserState :one
SELECT state
FROM users
WHERE id = @id
FOR SHARE;

-- name: LockUserStateToCount :one
SELECT state
FROM users
WHERE id = @id
FOR NO KEY UPDATE;

-- name: CountMetricCharts :one
SELECT count(*)
FROM metric_charts
WHERE user_id = @user_id;

-- name: CreateMetricChart :one
INSERT INTO metric_charts (user_id, target_type, target_id, source, name, query, unit, rank)
VALUES (@user_id, @target_type, @target_id, @source, @name, @query, @unit, @rank)
RETURNING id, user_id, target_type, target_id, source, name, query, unit, rank, created_at, updated_at;

-- name: GetMetricChart :one
SELECT id, user_id, target_type, target_id, source, name, query, unit, rank, created_at, updated_at
FROM metric_charts
WHERE id = @id;

-- name: ListMetricChartOwners :many
SELECT id, user_id
FROM metric_charts
WHERE id = ANY(@ids::uuid[]);

-- name: LockMetricChart :one
SELECT id, user_id, target_type, target_id, source, name, query, unit, rank, created_at, updated_at
FROM metric_charts
WHERE id = @id
FOR UPDATE;

-- name: UpdateMetricChart :one
UPDATE metric_charts
SET target_type = @target_type, target_id = @target_id, source = @source, name = @name,
    query = @query, unit = @unit, rank = @rank, updated_at = now()
WHERE id = @id
RETURNING id, user_id, target_type, target_id, source, name, query, unit, rank, created_at, updated_at;

-- name: PurgeMetricChart :execrows
DELETE FROM metric_charts
WHERE id = @id;
