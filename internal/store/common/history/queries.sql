-- name: InsertDesiredStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'desired_state', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');

-- name: InsertStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'state', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');

-- name: LockLatestChange :one
SELECT created_at, id, result, phase, from_state, to_state, error_code
FROM transition_history
WHERE target_id = @target_id AND target_type = @target_type AND category = @category
ORDER BY created_at DESC, id DESC
LIMIT 1
FOR UPDATE;

-- name: RaiseFailureAttempts :one
UPDATE transition_history
SET attempts = attempts + 1, message = sqlc.narg(message), updated_at = now()
WHERE created_at = @created_at AND id = @id
RETURNING attempts;

-- name: InsertStateFailure :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, phase, result, error_code, message)
VALUES (@target_type, @target_id, 'state', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), @phase, 'failure', sqlc.narg(error_code), sqlc.narg(message));
