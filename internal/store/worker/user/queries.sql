-- name: Current :many
SELECT u.id, u.state, COALESCE(u.desired_state, '')::text AS desired_state
FROM users u
WHERE u.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the user.
SELECT u.id
FROM users u
WHERE u.desired_state = 'purged' AND u.state = 'deleted'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = u.id AND h.target_type = 'user' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = u.state AND l.to_state = u.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY u.id
LIMIT @lim;

-- name: BeginPurgeOwnedCandidates :many
-- A user that its owner requested to purge goes from ready to purging with no soft delete.
SELECT u.id
FROM users u
WHERE u.desired_state = 'purged' AND u.state = 'ready'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = u.id AND h.target_type = 'user' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = u.state AND l.to_state = u.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY u.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT u.id
FROM users u
WHERE u.desired_state = 'purged' AND u.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = u.id AND h.target_type = 'user' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = u.state AND l.to_state = u.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
    AND NOT (
        EXISTS (SELECT 1 FROM deployments c WHERE c.owner_id = u.id)
        OR EXISTS (SELECT 1 FROM sessions c WHERE c.user_id = u.id AND c.state NOT IN ('terminated', 'cancelled'))
        OR EXISTS (SELECT 1 FROM session_groups c WHERE c.owner_user_id = u.id)
        OR EXISTS (SELECT 1 FROM session_templates c WHERE c.user_id = u.id)
        OR EXISTS (SELECT 1 FROM auto_generated_files c WHERE c.entity_type = 'user' AND c.entity_id = u.id)
        OR EXISTS (SELECT 1 FROM bootstrap_scripts c WHERE c.user_id = u.id)
        OR EXISTS (SELECT 1 FROM vfolder_auto_mounts c WHERE c.user_id = u.id)
        OR EXISTS (SELECT 1 FROM projects c WHERE c.creator_id = u.id AND c.type = 'personal')
    )
ORDER BY u.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE users u
SET state = 'purging', updated_at = now()
WHERE u.id = ANY(@ids::uuid[]) AND u.state = 'deleted' AND u.desired_state = 'purged'
RETURNING u.id;

-- name: BeginPurgeOwned :many
UPDATE users u
SET state = 'purging', deleted_at = now(), updated_at = now()
WHERE u.id = ANY(@ids::uuid[]) AND u.state = 'ready' AND u.desired_state = 'purged'
RETURNING u.id;

-- name: LockPurging :many
SELECT u.id
FROM users u
WHERE u.id = ANY(@ids::uuid[]) AND u.state = 'purging' AND u.desired_state = 'purged'
ORDER BY u.id
FOR UPDATE;

-- name: WithChildren :many
SELECT u.id
FROM users u
WHERE u.id = ANY(@ids::uuid[])
    AND (
        EXISTS (SELECT 1 FROM deployments c WHERE c.owner_id = u.id)
        OR EXISTS (SELECT 1 FROM sessions c WHERE c.user_id = u.id AND c.state NOT IN ('terminated', 'cancelled'))
        OR EXISTS (SELECT 1 FROM session_groups c WHERE c.owner_user_id = u.id)
        OR EXISTS (SELECT 1 FROM session_templates c WHERE c.user_id = u.id)
        OR EXISTS (SELECT 1 FROM auto_generated_files c WHERE c.entity_type = 'user' AND c.entity_id = u.id)
        OR EXISTS (SELECT 1 FROM bootstrap_scripts c WHERE c.user_id = u.id)
        OR EXISTS (SELECT 1 FROM vfolder_auto_mounts c WHERE c.user_id = u.id)
        OR EXISTS (SELECT 1 FROM projects c WHERE c.creator_id = u.id AND c.type = 'personal')
    );

-- name: DeleteUser :execrows
DELETE FROM users
WHERE id = @id;

-- name: DeleteUserErrorLogs :execrows
DELETE FROM error_logs
WHERE user_id = @user_id;

-- name: DeleteUserKeypairs :execrows
DELETE FROM keypairs
WHERE "user" = @user_id;

-- name: RequestPersonalProjectPurge :many
UPDATE projects
SET desired_state = 'purged', updated_at = now()
WHERE creator_id = @user_id AND type = 'personal' AND desired_state IS NULL AND state IN ('ready', 'deleted')
RETURNING id, state;

-- name: RequestChildrenCandidates :many
SELECT u.id
FROM users u
WHERE u.desired_state = 'purged' AND u.state = 'purging'
    AND EXISTS (SELECT 1 FROM projects p WHERE p.creator_id = u.id AND p.type = 'personal' AND p.desired_state IS NULL AND p.state IN ('ready', 'deleted'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = u.id AND h.target_type = 'user' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'request_children')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = u.state AND l.to_state = u.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY u.id
LIMIT @lim;
