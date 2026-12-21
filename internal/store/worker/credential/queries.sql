-- name: Current :many
SELECT c.id, c.state, COALESCE(c.desired_state, '')::text AS desired_state
FROM credentials c
WHERE c.id = ANY(@ids::uuid[]);

-- name: BeginPurgeCandidates :many
-- The backoff reads the last row of the phase after the last state change of the row
-- (a row whose from_state and to_state differ), the rule every Machine follows.
SELECT c.id
FROM credentials c
WHERE c.desired_state = 'purged' AND c.state = 'ready'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = c.id AND h.target_type = 'credential' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'begin_purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = c.state AND l.to_state = c.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY c.id
LIMIT @lim;

-- name: PurgeCandidates :many
SELECT c.id
FROM credentials c
WHERE c.desired_state = 'purged' AND c.state = 'purging'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = c.id AND h.target_type = 'credential' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = 'purge')
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = c.state AND l.to_state = c.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
    AND NOT (EXISTS (SELECT 1 FROM artifact_registries r WHERE r.credential_id = c.id) OR EXISTS (SELECT 1 FROM artifact_storages s WHERE s.credential_id = c.id) OR EXISTS (SELECT 1 FROM execution_environments e WHERE e.credential_id = c.id) OR EXISTS (SELECT 1 FROM artifact_revisions v WHERE v.import_credential_id = c.id) OR EXISTS (SELECT 1 FROM artifact_registry_scans q WHERE q.credential_id = c.id))
ORDER BY c.id
LIMIT @lim;

-- name: BeginPurge :many
UPDATE credentials c
SET state = 'purging', updated_at = now()
WHERE c.id = ANY(@ids::uuid[]) AND c.state = 'ready' AND c.desired_state = 'purged'
RETURNING c.id;

-- name: LockPurging :many
SELECT c.id
FROM credentials c
WHERE c.id = ANY(@ids::uuid[]) AND c.state = 'purging' AND c.desired_state = 'purged'
ORDER BY c.id
FOR UPDATE;

-- name: WithChildren :many
SELECT c.id
FROM credentials c
WHERE c.id = ANY(@ids::uuid[])
    AND (EXISTS (SELECT 1 FROM artifact_registries r WHERE r.credential_id = c.id) OR EXISTS (SELECT 1 FROM artifact_storages s WHERE s.credential_id = c.id) OR EXISTS (SELECT 1 FROM execution_environments e WHERE e.credential_id = c.id) OR EXISTS (SELECT 1 FROM artifact_revisions v WHERE v.import_credential_id = c.id) OR EXISTS (SELECT 1 FROM artifact_registry_scans q WHERE q.credential_id = c.id));

-- name: DeleteCredential :execrows
DELETE FROM credentials
WHERE id = @id;
