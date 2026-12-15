-- name: Current :many
SELECT i.id, i.state, COALESCE(i.desired_state, '')::text AS desired_state
FROM images i
WHERE i.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the image
-- (a row whose from_state and to_state differ), the rule every Machine follows.
SELECT i.id
FROM images i
WHERE i.desired_state IS NOT NULL AND i.desired_state = 'purged' AND i.state = 'deleted'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = i.id AND h.target_type = 'image' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = i.state AND l.to_state = i.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY i.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT i.id
FROM images i
WHERE i.desired_state IS NOT NULL AND i.desired_state = 'purged' AND i.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = i.id AND h.target_type = 'image' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = i.state AND l.to_state = i.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY i.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE images i
SET state = 'purging', updated_at = now()
WHERE i.id = ANY(@ids::uuid[]) AND i.state = 'deleted' AND i.desired_state = 'purged'
RETURNING i.id;

-- name: LockPurging :many
SELECT i.id
FROM images i
WHERE i.id = ANY(@ids::uuid[]) AND i.state = 'purging' AND i.desired_state = 'purged'
ORDER BY i.id
FOR UPDATE;

-- name: DeleteImage :execrows
DELETE FROM images
WHERE id = @id;
