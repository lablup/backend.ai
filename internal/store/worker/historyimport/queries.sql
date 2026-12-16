-- name: GetImport :one
SELECT created_at, id, skipped, completed_at FROM transition_history_imports WHERE source = @source;

-- name: SaveImport :exec
-- Moves the position to the last row of a batch and adds the rows the batch skipped. completed_at
-- is set once the source has no row left.
INSERT INTO transition_history_imports (source, created_at, id, skipped, completed_at)
VALUES (@source, @created_at, @id, @skipped, sqlc.narg(completed_at))
ON CONFLICT (source) DO UPDATE
SET created_at = EXCLUDED.created_at, id = EXCLUDED.id,
    skipped = transition_history_imports.skipped + EXCLUDED.skipped, completed_at = EXCLUDED.completed_at;

-- name: InsertImported :exec
INSERT INTO transition_history (id, created_at, updated_at, target_type, target_id, category, from_state, to_state,
    actor_type, phase, result, error_code, message, attempts, sub_steps)
SELECT r.id, r.created_at, r.updated_at, r.target_type, r.target_id, 'state', NULLIF(r.from_state, ''), r.to_state,
    'worker', NULLIF(r.phase, ''), r.result, NULLIF(r.error_code, ''), NULLIF(r.message, ''), r.attempts, NULLIF(r.sub_steps, '')::jsonb
FROM (
    SELECT unnest(@ids::uuid[]) AS id, unnest(@created_ats::timestamptz[]) AS created_at, unnest(@updated_ats::timestamptz[]) AS updated_at,
        unnest(@target_types::text[]) AS target_type, unnest(@target_ids::uuid[]) AS target_id,
        unnest(@from_states::text[]) AS from_state, unnest(@to_states::text[]) AS to_state, unnest(@phases::text[]) AS phase,
        unnest(@results::text[]) AS result, unnest(@error_codes::text[]) AS error_code, unnest(@messages::text[]) AS message,
        unnest(@attempts::integer[]) AS attempts, unnest(@sub_steps::text[]) AS sub_steps
) r
ON CONFLICT (created_at, id) DO NOTHING;

-- name: ReadSessionHistory :many
-- The copy reads the whole old table, newest first: there is no index on created_at. Remove the mark when it has one.
/* @sqlc-vet-disable */
SELECT id, session_id AS target_id, ''::text AS category, phase, from_status, to_status, result, error_code, message,
    sub_steps::text AS sub_steps, attempts, created_at, updated_at
FROM session_scheduling_history
WHERE created_at >= @since::timestamptz AND (created_at, id) < (@after_created_at::timestamptz, @after_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @batch::integer;

-- name: ReadKernelHistory :many
-- The copy reads the whole old table, newest first: there is no index on created_at. Remove the mark when it has one.
/* @sqlc-vet-disable */
SELECT id, kernel_id AS target_id, ''::text AS category, phase, from_status, to_status, result, error_code, message,
    ''::text AS sub_steps, attempts, created_at, updated_at
FROM kernel_scheduling_history
WHERE created_at >= @since::timestamptz AND (created_at, id) < (@after_created_at::timestamptz, @after_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @batch::integer;

-- name: ReadDeploymentHistory :many
-- The copy reads the whole old table, newest first: there is no index on created_at. Remove the mark when it has one.
/* @sqlc-vet-disable */
SELECT id, deployment_id AS target_id, handler_category AS category, phase, from_status, to_status, result, error_code, message,
    sub_steps::text AS sub_steps, attempts, created_at, updated_at
FROM deployment_history
WHERE created_at >= @since::timestamptz AND (created_at, id) < (@after_created_at::timestamptz, @after_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @batch::integer;

-- name: ReadRouteHistory :many
-- The copy reads the whole old table, newest first: there is no index on created_at. Remove the mark when it has one.
/* @sqlc-vet-disable */
SELECT id, route_id AS target_id, category, phase, from_status, to_status, result, error_code, message,
    sub_steps::text AS sub_steps, attempts, created_at, updated_at
FROM route_history
WHERE created_at >= @since::timestamptz AND (created_at, id) < (@after_created_at::timestamptz, @after_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @batch::integer;

-- name: ReadReplicaGroupHistory :many
-- The copy reads the whole old table, newest first: there is no index on created_at. Remove the mark when it has one.
/* @sqlc-vet-disable */
SELECT id, replica_group_id AS target_id, category, phase, from_status, to_status, result, error_code, message,
    sub_steps::text AS sub_steps, attempts, created_at, updated_at
FROM replica_group_history
WHERE created_at >= @since::timestamptz AND (created_at, id) < (@after_created_at::timestamptz, @after_id::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @batch::integer;

-- name: PartitionExists :one
-- The name of the table when it exists, else empty.
SELECT COALESCE(to_regclass(@name::text)::text, '')::text AS found;
