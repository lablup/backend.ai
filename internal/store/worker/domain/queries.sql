-- name: Current :many
SELECT d.id, d.state, COALESCE(d.desired_state, '')::text AS desired_state
FROM domains d
WHERE d.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the domain
-- (a row whose from_state and to_state differ), the rule every Machine follows.
SELECT d.id
FROM domains d
WHERE d.desired_state IS NOT NULL AND d.desired_state = 'purged' AND d.state = 'deleted'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'domain' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT d.id
FROM domains d
WHERE d.desired_state IS NOT NULL AND d.desired_state = 'purged' AND d.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'domain' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
    AND NOT EXISTS (SELECT 1 FROM projects p WHERE p.domain_id = d.id)
    AND NOT EXISTS (SELECT 1 FROM users u WHERE u.domain_id = d.id)
ORDER BY d.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE domains d
SET state = 'purging', updated_at = now()
WHERE d.id = ANY(@ids::uuid[]) AND d.state = 'deleted' AND d.desired_state = 'purged'
RETURNING d.id;

-- name: LockPurging :many
SELECT d.id
FROM domains d
WHERE d.id = ANY(@ids::uuid[]) AND d.state = 'purging' AND d.desired_state = 'purged'
ORDER BY d.id
FOR UPDATE;

-- name: WithChildren :many
SELECT d.id
FROM domains d
WHERE d.id = ANY(@ids::uuid[])
    AND (
        EXISTS (SELECT 1 FROM projects p WHERE p.domain_id = d.id)
        OR EXISTS (SELECT 1 FROM users u WHERE u.domain_id = d.id)
    );

-- name: DeleteDomain :execrows
DELETE FROM domains
WHERE id = @id;

-- name: DeleteDomainFragments :many
DELETE FROM app_config_fragments
WHERE scope_type = 'domain' AND scope_id = @domain_id
RETURNING id;

-- name: RequestChildrenCandidates :many
SELECT d.id
FROM domains d
WHERE d.desired_state = 'purged' AND d.state = 'purging'
    AND (
        EXISTS (SELECT 1 FROM projects p WHERE p.domain_id = d.id AND p.desired_state IS NULL AND p.state IN ('ready', 'deleted'))
        OR EXISTS (SELECT 1 FROM users u WHERE u.domain_id = d.id AND u.desired_state IS NULL AND u.state IN ('ready', 'deleted'))
    )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = d.id AND h.target_type = 'domain' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'request_children')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = d.state AND l.to_state = d.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY d.id
LIMIT @lim;

-- name: RequestProjectsPurge :many
UPDATE projects
SET desired_state = 'purged', updated_at = now()
WHERE domain_id = @domain_id AND desired_state IS NULL AND state IN ('ready', 'deleted')
RETURNING id;

-- name: RequestUsersPurge :many
UPDATE users
SET desired_state = 'purged', updated_at = now()
WHERE domain_id = @domain_id AND desired_state IS NULL AND state IN ('ready', 'deleted')
RETURNING id;

-- name: Notify :exec
SELECT pg_notify(@channel::text, @payload::text);
