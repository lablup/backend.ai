-- name: InsertDesiredStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'request', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');

-- name: InsertStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'lifecycle', @from_state, @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');

-- name: ListTransitions :many
SELECT id, created_at, category, from_state, to_state, actor_type, actor_id, result, error_code, message, attempts
FROM transition_history
WHERE target_id = @target_id
ORDER BY created_at DESC, id DESC
LIMIT @page_limit OFFSET @page_offset;

-- name: CountTransitions :one
SELECT count(*)
FROM transition_history
WHERE target_id = @target_id;
