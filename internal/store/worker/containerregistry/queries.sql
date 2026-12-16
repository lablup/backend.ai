-- name: Current :many
SELECT r.id, r.state, COALESCE(r.desired_state, '')::text AS desired_state
FROM container_registries r
WHERE r.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the row
-- (a row whose from_state and to_state differ), the rule every Machine follows.
SELECT r.id
FROM container_registries r
WHERE r.desired_state = 'purged' AND r.state = 'ready'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'container_registry' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT r.id
FROM container_registries r
WHERE r.desired_state = 'purged' AND r.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'container_registry' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
    AND NOT EXISTS (SELECT 1 FROM container_registry_namespaces n WHERE n.registry_id = r.id)
ORDER BY r.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE container_registries r
SET state = 'purging', updated_at = now()
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'ready' AND r.desired_state = 'purged'
RETURNING r.id;

-- name: LockPurging :many
SELECT r.id
FROM container_registries r
WHERE r.id = ANY(@ids::uuid[]) AND r.state = 'purging' AND r.desired_state = 'purged'
ORDER BY r.id
FOR UPDATE;

-- name: WithChildren :many
SELECT r.id
FROM container_registries r
WHERE r.id = ANY(@ids::uuid[])
    AND EXISTS (SELECT 1 FROM container_registry_namespaces n WHERE n.registry_id = r.id);

-- name: RequestChildrenCandidates :many
SELECT r.id
FROM container_registries r
WHERE r.desired_state = 'purged' AND r.state = 'purging'
    AND EXISTS (SELECT 1 FROM container_registry_namespaces n WHERE n.registry_id = r.id AND n.desired_state IS NULL)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = r.id AND h.target_type = 'container_registry' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'request_children')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = r.state AND l.to_state = r.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY r.id
LIMIT @lim;

-- name: RequestNamespacesPurge :many
UPDATE container_registry_namespaces
SET desired_state = 'purged', updated_at = now()
WHERE registry_id = @registry_id AND desired_state IS NULL AND state = 'ready'
RETURNING id;

-- name: DeleteContainerRegistry :execrows
DELETE FROM container_registries
WHERE id = @id;
