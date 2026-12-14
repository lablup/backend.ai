-- name: InsertDesiredStateChange :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, result)
VALUES (@target_type, @target_id, 'desired_state', sqlc.narg(from_state), @to_state, sqlc.narg(actor_type), sqlc.narg(actor_id), 'success');

-- name: InsertStateChanges :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, phase, result, error_code, message)
SELECT c.target_type, c.target_id, 'state', NULLIF(c.from_state, ''), c.to_state, sqlc.narg(actor_type), sqlc.narg(actor_id),
    NULLIF(c.phase, ''), c.result, NULLIF(c.error_code, ''), NULLIF(c.message, '')
FROM (
    SELECT unnest(@target_types::text[]) AS target_type, unnest(@target_ids::uuid[]) AS target_id,
        unnest(@from_states::text[]) AS from_state, unnest(@to_states::text[]) AS to_state, unnest(@results::text[]) AS result,
        unnest(@phases::text[]) AS phase, unnest(@error_codes::text[]) AS error_code, unnest(@messages::text[]) AS message
) c;

-- name: LockLatestChanges :many
-- The row a failure of the phase merges into: the last row of the target that is a state
-- change (from and to differ, a NULL from included) or has the phase. A row of another phase
-- between them does not hide it.
SELECT l.target_id, l.created_at, l.id, l.result, l.phase, l.from_state, l.to_state, l.error_code
FROM (
    SELECT unnest(@target_ids::uuid[]) AS target_id, unnest(@target_types::text[]) AS target_type, unnest(@phases::text[]) AS phase
) t
CROSS JOIN LATERAL (
    SELECT h.target_id, h.created_at, h.id, h.result, h.phase, h.from_state, h.to_state, h.error_code
    FROM transition_history h
    WHERE h.target_id = t.target_id AND h.target_type = t.target_type AND h.category = 'state'
        AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = t.phase)
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
    FOR UPDATE
) l;

-- name: RaiseFailuresAttempts :exec
UPDATE transition_history h
SET attempts = h.attempts + 1, message = NULLIF(r.message, ''), updated_at = now()
FROM (
    SELECT unnest(@created_ats::timestamptz[]) AS created_at, unnest(@ids::uuid[]) AS id, unnest(@messages::text[]) AS message
) r
WHERE h.created_at = r.created_at AND h.id = r.id;

-- name: InsertStateFailures :exec
INSERT INTO transition_history (target_type, target_id, category, from_state, to_state, actor_type, actor_id, phase, result, error_code, message)
SELECT f.target_type, f.target_id, 'state', NULLIF(f.state, ''), f.state, sqlc.narg(actor_type), sqlc.narg(actor_id),
    f.phase, 'failure', NULLIF(f.error_code, ''), NULLIF(f.message, '')
FROM (
    SELECT unnest(@target_types::text[]) AS target_type, unnest(@target_ids::uuid[]) AS target_id,
        unnest(@states::text[]) AS state, unnest(@phases::text[]) AS phase,
        unnest(@error_codes::text[]) AS error_code, unnest(@messages::text[]) AS message
) f;
