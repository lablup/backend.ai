-- name: Current :many
SELECT n.id, n.state, COALESCE(n.desired_state, '')::text AS desired_state
FROM networks n
WHERE n.id = ANY(@ids::uuid[]);

-- name: ObservedCandidates :many
-- A creating network whose runtime object is in the observed state.
SELECT n.id
FROM networks n
WHERE n.state = 'creating' AND n.desired_state IS NULL AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'network' AND o.external_id = n.id::text AND o.observed_state = @observed::text)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'network' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: BeginPurgeCandidates :many
-- A network whose purge is requested and that no unfinished session names.
SELECT n.id
FROM networks n
WHERE n.state = @from_state AND n.desired_state = 'purged' AND NOT EXISTS (SELECT 1 FROM sessions c WHERE c.network_id = n.id AND c.state NOT IN ('terminated', 'cancelled'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'network' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: PurgeCandidates :many
-- A purging network whose runtime object is deleted, or that has none, and that no unfinished
-- session names.
SELECT n.id
FROM networks n
WHERE n.state = 'purging' AND n.desired_state = 'purged' AND NOT EXISTS (SELECT 1 FROM sessions c WHERE c.network_id = n.id AND c.state NOT IN ('terminated', 'cancelled'))
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'network' AND o.external_id = n.id::text AND o.observed_state IS DISTINCT FROM 'deleted')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'network' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: LockNetworks :many
SELECT n.id
FROM networks n
WHERE n.id = ANY(@ids::uuid[]) AND n.state = @from_state AND COALESCE(n.desired_state, '') = @desired_state::text
ORDER BY n.id
FOR UPDATE OF n;

-- name: ObservedNetworks :many
-- The networks of ids whose runtime object is in the observed state, with what it reported.
SELECT n.id, o.observed
FROM networks n
JOIN runtime_objects o ON o.external_kind = 'network' AND o.external_id = n.id::text
WHERE n.id = ANY(@ids::uuid[]) AND o.observed_state = @observed::text;

-- name: ReferencedNetworks :many
SELECT n.id
FROM networks n
WHERE n.id = ANY(@ids::uuid[]) AND EXISTS (SELECT 1 FROM sessions c WHERE c.network_id = n.id AND c.state NOT IN ('terminated', 'cancelled'));

-- name: DeletedNetworks :many
-- The networks of ids whose runtime object is deleted or missing.
SELECT n.id
FROM networks n
WHERE n.id = ANY(@ids::uuid[])
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'network' AND o.external_id = n.id::text AND o.observed_state IS DISTINCT FROM 'deleted');

-- name: MoveNetworks :many
UPDATE networks n
SET state = @to_state::text, state_changed_at = now(), updated_at = now()
WHERE n.id = ANY(@ids::uuid[]) AND n.state = @from_state AND COALESCE(n.desired_state, '') = @desired_state::text
RETURNING n.id;

-- name: DeleteNetwork :execrows
DELETE FROM networks
WHERE id = @id AND state = 'purging';

-- name: CreateCandidates :many
-- The creating networks whose runtime object has no final report, that the Action has not asked
-- for within the poll interval.
SELECT n.id
FROM networks n
WHERE n.state = 'creating' AND n.desired_state IS NULL AND NOT (n.id = ANY(@skip::uuid[]))
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'network' AND o.external_id = n.id::text AND o.observed_state IN ('created', 'failed'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'network' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: RepairCandidates :many
-- The ready networks that the Action has not checked within the poll interval and that no purge
-- request ends. Every ready network is a candidate in each poll interval, so the cost grows with
-- the number of networks: the batch limit and the interval bound it, and the check is one Observe
-- call for each environment of the batch, which reads the cache of the runtime (the policy of the
-- network is compared with the cached one, so a network that is as wanted costs no kube API call).
SELECT n.id
FROM networks n
WHERE n.state = 'ready' AND n.desired_state IS NULL AND NOT (n.id = ANY(@skip::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'network' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: DeleteCandidates :many
-- The purging networks whose runtime object is not deleted yet.
SELECT n.id
FROM networks n
WHERE n.state = 'purging' AND n.desired_state = 'purged' AND NOT (n.id = ANY(@skip::uuid[]))
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'network' AND o.external_id = n.id::text AND o.observed_state IS DISTINCT FROM 'deleted')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = n.id AND h.target_type = 'network' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = n.state AND l.to_state = n.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY n.id
LIMIT @lim;

-- name: NetworksOf :many
SELECT n.id, n.name, n.driver, n.allowed_scope, n.project_id
FROM networks n
WHERE n.id = ANY(@ids::uuid[]);

-- name: RegisterObjects :exec
INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
SELECT 'network', n.id::text, 'network', n.id
FROM networks n
WHERE n.id = ANY(@ids::uuid[])
ON CONFLICT (external_kind, external_id) DO NOTHING;

-- name: LastRows :many
-- The last row of the phase after the last state change of each target.
SELECT DISTINCT ON (h.target_id) h.target_id, h.result, h.from_state, h.to_state
FROM transition_history h
WHERE h.target_type = 'network' AND h.target_id = ANY(@ids::uuid[]) AND h.category = 'state'
    AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
ORDER BY h.target_id, h.created_at DESC, h.id DESC;

-- name: TimedOutCandidates :many
-- A creating network whose runtime object was registered (the first create attempt) longer ago
-- than the timeout and has no final report. The time of the registration is the timestamp of the
-- version 7 id of the object. A network with no object, such as one created while the worker was
-- down or had not loaded its environments, never times out.
SELECT n.id
FROM networks n
JOIN runtime_objects o ON o.external_kind = 'network' AND o.external_id = n.id::text
WHERE n.state = 'creating' AND n.desired_state IS NULL
    AND o.observed_state IS DISTINCT FROM 'created' AND o.observed_state IS DISTINCT FROM 'failed'
    AND to_timestamp(('x' || substr(replace(o.id::text, '-', ''), 1, 12))::bit(48)::bigint / 1000.0) < now() - sqlc.arg(timeout_seconds)::float8 * interval '1 second'
ORDER BY n.id
LIMIT @lim;

-- name: TimedOutNetworks :many
-- The networks of ids that meet the condition of TimedOutCandidates.
SELECT n.id
FROM networks n
JOIN runtime_objects o ON o.external_kind = 'network' AND o.external_id = n.id::text
WHERE n.id = ANY(@ids::uuid[]) AND n.state = 'creating' AND n.desired_state IS NULL
    AND o.observed_state IS DISTINCT FROM 'created' AND o.observed_state IS DISTINCT FROM 'failed'
    AND to_timestamp(('x' || substr(replace(o.id::text, '-', ''), 1, 12))::bit(48)::bigint / 1000.0) < now() - sqlc.arg(timeout_seconds)::float8 * interval '1 second';
