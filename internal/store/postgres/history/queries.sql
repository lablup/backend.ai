-- name: InsertDesiredStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'desired_state', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');

-- name: InsertStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'state', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');
