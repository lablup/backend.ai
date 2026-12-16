-- name: Current :many
SELECT n.id, n.state, COALESCE(n.desired_state, '')::text AS desired_state
FROM container_registry_namespaces n
WHERE n.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the row
-- (a row whose from_state and to_state differ), the rule every Machine follows.
SELECT n.id
FROM container_registry_namespaces n
WHERE n.desired_state = 'purged' AND n.state = 'ready'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'container_registry_namespace' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT n.id
FROM container_registry_namespaces n
WHERE n.desired_state = 'purged' AND n.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'container_registry_namespace' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
    AND NOT EXISTS (SELECT 1 FROM images i WHERE i.namespace_id = n.id)
ORDER BY n.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE container_registry_namespaces n
SET state = 'purging', updated_at = now()
WHERE n.id = ANY(@ids::uuid[]) AND n.state = 'ready' AND n.desired_state = 'purged'
RETURNING n.id;

-- name: LockPurging :many
SELECT n.id
FROM container_registry_namespaces n
WHERE n.id = ANY(@ids::uuid[]) AND n.state = 'purging' AND n.desired_state = 'purged'
ORDER BY n.id
FOR UPDATE;

-- name: WithChildren :many
SELECT n.id
FROM container_registry_namespaces n
WHERE n.id = ANY(@ids::uuid[])
    AND EXISTS (SELECT 1 FROM images i WHERE i.namespace_id = n.id);

-- name: RequestChildrenCandidates :many
SELECT n.id
FROM container_registry_namespaces n
WHERE n.desired_state = 'purged' AND n.state = 'purging'
    AND EXISTS (SELECT 1 FROM images i WHERE i.namespace_id = n.id AND i.desired_state IS NULL AND i.state IN ('ready', 'deleted'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'container_registry_namespace' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'request_children')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: RequestImagesPurge :many
-- A ready image is soft deleted with the request: an image takes a purge request only when it
-- is deleted or purging. from_state is the state the image had.
WITH target AS (
    SELECT i.id, i.state
    FROM images i
    WHERE i.namespace_id = @namespace_id AND i.desired_state IS NULL AND i.state IN ('ready', 'deleted')
    ORDER BY i.id
    FOR UPDATE
)
UPDATE images i
SET desired_state = 'purged', state = 'deleted', deleted_at = COALESCE(i.deleted_at, now()), updated_at = now()
FROM target t
WHERE i.id = t.id
RETURNING i.id, t.state AS from_state;

-- name: DeleteContainerRegistryNamespace :execrows
DELETE FROM container_registry_namespaces
WHERE id = @id;
