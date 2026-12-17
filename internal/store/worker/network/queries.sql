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
-- The networks of ids with the environment each is stored in, and what the kernels of the
-- unfinished sessions that name it tell: how many kernels have no agent yet, how many execution
-- environments their agents belong to (an agent no environment reported counts as one) and the
-- id of the first.
SELECT n.id, n.name, n.driver, n.execution_environment_id AS stored_environment_id,
    (SELECT count(*)
        FROM sessions s
        JOIN kernels k ON k.session_id = s.id AND k.is_current
        WHERE s.network_id = n.id AND s.state NOT IN ('terminated', 'cancelled') AND k.agent_id IS NULL)::int AS unplaced,
    (SELECT count(DISTINCT COALESCE(a.execution_environment_id::text, ''))
        FROM sessions s
        JOIN kernels k ON k.session_id = s.id AND k.is_current
        JOIN agents a ON a.id = k.agent_id
        WHERE s.network_id = n.id AND s.state NOT IN ('terminated', 'cancelled'))::int AS environments,
    (SELECT a.execution_environment_id
        FROM sessions s
        JOIN kernels k ON k.session_id = s.id AND k.is_current
        JOIN agents a ON a.id = k.agent_id
        WHERE s.network_id = n.id AND s.state NOT IN ('terminated', 'cancelled') AND a.execution_environment_id IS NOT NULL
        ORDER BY a.execution_environment_id
        LIMIT 1) AS environment_id
FROM networks n
WHERE n.id = ANY(@ids::uuid[]);

-- name: PinNetworkEnvironment :exec
-- Stores the environment that holds a network, once.
UPDATE networks
SET execution_environment_id = @environment_id
WHERE id = @id AND execution_environment_id IS NULL;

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
