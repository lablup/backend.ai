-- name: Current :many
SELECT s.id, s.state, s.desired_state
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]);

-- name: KernelCurrent :many
SELECT k.id, k.state
FROM kernels k
WHERE k.id = ANY(@ids::uuid[]);

-- name: RequestCandidates :many
-- A transition that an api request causes: the state and the desired state only.
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: ForceCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NOT NULL AND s.terminated_at IS NULL
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: ScheduleCandidates :many
-- The sessions that can be placed now, apart from their GPU: a session whose owner, project or
-- domain is at its limit of concurrent sessions, or whose resource group has no alive agent that can
-- take it, waits and is left out. The cuda.mem of whole devices follows the device the placement
-- chooses; the store leaves out the sessions whose GPU no agent has room for. A session with a
-- dependency that has not terminated in success waits and is left out. A page follows the
-- session of after_id, all from the first with NULL. The count of the sessions that hold resources
-- is read once for every scope.
WITH held AS (
    SELECT hs.user_id, hs.project_id, hs.resource_group_id, hp.domain_id
    FROM sessions hs
    JOIN projects hp ON hp.id = hs.project_id
    WHERE hs.state = ANY(@holding::text[]) AND hs.state NOT IN ('stopped', 'terminated', 'cancelled')
    -- One row for each replica that runs without a session (store/common/replicausage).
    UNION ALL
    SELECT unnest(@replica_user_ids::uuid[]), unnest(@replica_project_ids::uuid[]),
        unnest(@replica_group_ids::uuid[]), unnest(@replica_domain_ids::uuid[])
),
by_user AS (SELECT user_id AS scope_id, NULL::uuid AS resource_group_id, count(*) AS n FROM held GROUP BY user_id),
by_user_group AS (SELECT user_id AS scope_id, resource_group_id, count(*) AS n FROM held GROUP BY user_id, resource_group_id),
by_project AS (SELECT project_id AS scope_id, NULL::uuid AS resource_group_id, count(*) AS n FROM held GROUP BY project_id),
by_project_group AS (SELECT project_id AS scope_id, resource_group_id, count(*) AS n FROM held GROUP BY project_id, resource_group_id),
by_domain AS (SELECT domain_id AS scope_id, NULL::uuid AS resource_group_id, count(*) AS n FROM held GROUP BY domain_id),
by_domain_group AS (SELECT domain_id AS scope_id, resource_group_id, count(*) AS n FROM held GROUP BY domain_id, resource_group_id)
SELECT s.id, s.tier, s.created_at, s.resource_group_id, s.cluster_mode, s.agent_selection_policy
FROM sessions s
JOIN projects sp ON sp.id = s.project_id
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL AND (s.requested_starts_at IS NULL OR s.requested_starts_at <= now())
    AND NOT EXISTS (
        SELECT 1
        FROM session_dependencies dep
        JOIN sessions ds ON ds.id = dep.depends_on
        WHERE dep.session_id = s.id AND (ds.state <> 'terminated' OR ds.result <> 'success')
    )
    AND (
        sqlc.narg(after_id)::uuid IS NULL
        OR s.tier < @after_tier::integer
        OR (s.tier = @after_tier::integer AND (s.created_at, s.id) > (@after_created_at::timestamptz, sqlc.narg(after_id)::uuid))
    )
    AND EXISTS (
        SELECT 1
        FROM agents ag
        WHERE ag.resource_group_id = s.resource_group_id AND ag.schedulable
            AND agent_label_selected(ag.resource_group_id, ag.execution_environment_id, ag.node_label_value)
            AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = ag.id AND o.observed_state = 'alive')
            AND (
                s.cluster_mode <> 'single-node'
                OR NOT EXISTS (
                    SELECT 1
                    FROM (
                        SELECT al.resource_slot_type_id,
                            sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN 0 ELSE al.requested END) AS demand
                        FROM kernels k
                        JOIN kernel_groups g ON g.id = k.kernel_group_id
                        JOIN resource_allocations al ON al.kernel_id = k.id AND al.freed_at IS NULL
                        JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
                        WHERE k.session_id = s.id AND k.is_current
                        GROUP BY al.resource_slot_type_id
                    ) d
                    LEFT JOIN agent_resources r ON r.agent_id = ag.id AND r.resource_slot_type_id = d.resource_slot_type_id
                    WHERE COALESCE(r.capacity - r.prereserved - r.reserved - r.used, 0) < d.demand
                )
            )
    )
    AND NOT EXISTS (
        SELECT 1 FROM users u
        JOIN resource_policies p ON p.id = u.resource_policy_id
        LEFT JOIN by_user c ON c.scope_id = u.id
        WHERE u.id = s.user_id AND p.max_concurrent_sessions IS NOT NULL AND COALESCE(c.n, 0) >= p.max_concurrent_sessions
    )
    AND NOT EXISTS (
        SELECT 1 FROM user_resource_group_assignments a
        JOIN resource_policies p ON p.id = a.resource_policy_id
        LEFT JOIN by_user_group c ON c.scope_id = a.user_id AND c.resource_group_id = a.resource_group_id
        WHERE a.user_id = s.user_id AND a.resource_group_id = s.resource_group_id
            AND p.max_concurrent_sessions IS NOT NULL AND COALESCE(c.n, 0) >= p.max_concurrent_sessions
    )
    AND NOT EXISTS (
        SELECT 1 FROM resource_policies p
        LEFT JOIN by_project c ON c.scope_id = sp.id
        WHERE p.id = sp.resource_policy_id AND p.max_concurrent_sessions IS NOT NULL AND COALESCE(c.n, 0) >= p.max_concurrent_sessions
    )
    AND NOT EXISTS (
        SELECT 1 FROM project_resource_group_assignments a
        JOIN resource_policies p ON p.id = a.resource_policy_id
        LEFT JOIN by_project_group c ON c.scope_id = a.project_id AND c.resource_group_id = a.resource_group_id
        WHERE a.project_id = sp.id AND a.resource_group_id = s.resource_group_id
            AND p.max_concurrent_sessions IS NOT NULL AND COALESCE(c.n, 0) >= p.max_concurrent_sessions
    )
    AND NOT EXISTS (
        SELECT 1 FROM domains d
        JOIN resource_policies p ON p.id = d.resource_policy_id
        LEFT JOIN by_domain c ON c.scope_id = d.id
        WHERE d.id = sp.domain_id AND p.max_concurrent_sessions IS NOT NULL AND COALESCE(c.n, 0) >= p.max_concurrent_sessions
    )
    AND NOT EXISTS (
        SELECT 1 FROM domain_resource_group_assignments a
        JOIN resource_policies p ON p.id = a.resource_policy_id
        LEFT JOIN by_domain_group c ON c.scope_id = a.domain_id AND c.resource_group_id = a.resource_group_id
        WHERE a.domain_id = sp.domain_id AND a.resource_group_id = s.resource_group_id
            AND p.max_concurrent_sessions IS NOT NULL AND COALESCE(c.n, 0) >= p.max_concurrent_sessions
    )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.tier DESC, s.created_at, s.id
LIMIT @lim;

-- name: RecordWaitReasons :exec
-- Classifies the pending sessions that the conditions of ScheduleCandidates leave out, the backoff
-- apart, and writes the reason of at most @lim of those whose reason changed, in the order of the
-- scan; only_id restricts it to one session. The first of these holds: a dependency that ended
-- without success, a dependency that has not ended, the requested start time, the limit of
-- concurrent sessions, no agent with free capacity. A session none of them holds loses a reason of
-- the first four kinds, and a no_agent reason with the message of this statement; a no_agent reason
-- of the placement or of the GPU scan has another message and stays. The session and the
-- dependency are locked, one another transaction holds is skipped, and a session that left pending
-- is not written.
WITH held AS (
    SELECT hs.user_id, hs.project_id, hs.resource_group_id, hp.domain_id
    FROM sessions hs
    JOIN projects hp ON hp.id = hs.project_id
    WHERE hs.state = ANY(@holding::text[]) AND hs.state NOT IN ('stopped', 'terminated', 'cancelled')
    -- One row for each replica that runs without a session (store/common/replicausage).
    UNION ALL
    SELECT unnest(@replica_user_ids::uuid[]), unnest(@replica_project_ids::uuid[]),
        unnest(@replica_group_ids::uuid[]), unnest(@replica_domain_ids::uuid[])
),
by_user AS (SELECT user_id AS scope_id, NULL::uuid AS resource_group_id, count(*) AS n FROM held GROUP BY user_id),
by_user_group AS (SELECT user_id AS scope_id, resource_group_id, count(*) AS n FROM held GROUP BY user_id, resource_group_id),
by_project AS (SELECT project_id AS scope_id, NULL::uuid AS resource_group_id, count(*) AS n FROM held GROUP BY project_id),
by_project_group AS (SELECT project_id AS scope_id, resource_group_id, count(*) AS n FROM held GROUP BY project_id, resource_group_id),
by_domain AS (SELECT domain_id AS scope_id, NULL::uuid AS resource_group_id, count(*) AS n FROM held GROUP BY domain_id),
by_domain_group AS (SELECT domain_id AS scope_id, resource_group_id, count(*) AS n FROM held GROUP BY domain_id, resource_group_id),
verdicts AS MATERIALIZED (
    SELECT s.id, s.tier, s.created_at,
        CASE
            WHEN dep.id IS NOT NULL THEN CASE WHEN dep.ended THEN 'dependency_failed' ELSE 'dependency' END
            WHEN s.requested_starts_at > now() THEN 'start_time'
            WHEN lim.scope IS NOT NULL THEN 'session_limit'
            WHEN NOT EXISTS (
        SELECT 1
        FROM agents ag
        WHERE ag.resource_group_id = s.resource_group_id AND ag.schedulable
            AND agent_label_selected(ag.resource_group_id, ag.execution_environment_id, ag.node_label_value)
            AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.target_type = 'agent' AND o.target_id = ag.id AND o.observed_state = 'alive')
            AND (
                s.cluster_mode <> 'single-node'
                OR NOT EXISTS (
                    SELECT 1
                    FROM (
                        SELECT al.resource_slot_type_id,
                            sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN 0 ELSE al.requested END) AS demand
                        FROM kernels k
                        JOIN kernel_groups g ON g.id = k.kernel_group_id
                        JOIN resource_allocations al ON al.kernel_id = k.id AND al.freed_at IS NULL
                        JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
                        WHERE k.session_id = s.id AND k.is_current
                        GROUP BY al.resource_slot_type_id
                    ) d
                    LEFT JOIN agent_resources r ON r.agent_id = ag.id AND r.resource_slot_type_id = d.resource_slot_type_id
                    WHERE COALESCE(r.capacity - r.prereserved - r.reserved - r.used, 0) < d.demand
                )
            )
            ) THEN 'no_agent'
        END::text AS kind,
        CASE
            WHEN dep.id IS NOT NULL AND dep.ended THEN format('The session "%s" (%s) it depends on ended without success.', dep.name, dep.id)
            WHEN dep.id IS NOT NULL THEN format('Waiting for the session "%s" (%s) it depends on to succeed.', dep.name, dep.id)
            WHEN s.requested_starts_at > now() THEN format('Waiting for the requested start time %s.', to_char(s.requested_starts_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
            WHEN lim.scope IS NOT NULL THEN format('The %s is at the limit of %s concurrent sessions%s.', lim.scope, lim.most, CASE WHEN lim.per_group THEN ' for this resource group' ELSE '' END)
            ELSE sqlc.arg(no_capacity_message)::text
        END::text AS message,
        dep.id AS depends_on,
        CASE WHEN dep.id IS NULL AND (s.requested_starts_at IS NULL OR s.requested_starts_at <= now()) THEN lim.scope END AS limit_scope
    FROM sessions s
    JOIN projects sp ON sp.id = s.project_id
    LEFT JOIN LATERAL (
        SELECT ds.id, COALESCE(ds.name, '') AS name, ds.state IN ('terminated', 'cancelled') AS ended
        FROM session_dependencies d
        JOIN sessions ds ON ds.id = d.depends_on
        WHERE d.session_id = s.id AND (ds.state <> 'terminated' OR ds.result <> 'success')
        ORDER BY ds.state IN ('terminated', 'cancelled') DESC, ds.id
        LIMIT 1
    ) dep ON true
    LEFT JOIN LATERAL (
        SELECT l.scope, l.per_group, l.most
        FROM (
            SELECT 1 AS ord, 'user'::text AS scope, false AS per_group, p.max_concurrent_sessions AS most, COALESCE(c.n, 0) AS n
            FROM users u
            JOIN resource_policies p ON p.id = u.resource_policy_id
            LEFT JOIN by_user c ON c.scope_id = u.id
            WHERE u.id = s.user_id
            UNION ALL
            SELECT 2 AS ord, 'user'::text AS scope, true AS per_group, p.max_concurrent_sessions AS most, COALESCE(c.n, 0) AS n
            FROM user_resource_group_assignments a
            JOIN resource_policies p ON p.id = a.resource_policy_id
            LEFT JOIN by_user_group c ON c.scope_id = a.user_id AND c.resource_group_id = a.resource_group_id
            WHERE a.user_id = s.user_id AND a.resource_group_id = s.resource_group_id
            UNION ALL
            SELECT 3 AS ord, 'project'::text AS scope, false AS per_group, p.max_concurrent_sessions AS most, COALESCE(c.n, 0) AS n
            FROM resource_policies p
            LEFT JOIN by_project c ON c.scope_id = sp.id
            WHERE p.id = sp.resource_policy_id
            UNION ALL
            SELECT 4 AS ord, 'project'::text AS scope, true AS per_group, p.max_concurrent_sessions AS most, COALESCE(c.n, 0) AS n
            FROM project_resource_group_assignments a
            JOIN resource_policies p ON p.id = a.resource_policy_id
            LEFT JOIN by_project_group c ON c.scope_id = a.project_id AND c.resource_group_id = a.resource_group_id
            WHERE a.project_id = sp.id AND a.resource_group_id = s.resource_group_id
            UNION ALL
            SELECT 5 AS ord, 'domain'::text AS scope, false AS per_group, p.max_concurrent_sessions AS most, COALESCE(c.n, 0) AS n
            FROM domains d
            JOIN resource_policies p ON p.id = d.resource_policy_id
            LEFT JOIN by_domain c ON c.scope_id = d.id
            WHERE d.id = sp.domain_id
            UNION ALL
            SELECT 6 AS ord, 'domain'::text AS scope, true AS per_group, p.max_concurrent_sessions AS most, COALESCE(c.n, 0) AS n
            FROM domain_resource_group_assignments a
            JOIN resource_policies p ON p.id = a.resource_policy_id
            LEFT JOIN by_domain_group c ON c.scope_id = a.domain_id AND c.resource_group_id = a.resource_group_id
            WHERE a.domain_id = sp.domain_id AND a.resource_group_id = s.resource_group_id
        ) l
        WHERE l.most IS NOT NULL AND l.n >= l.most
        ORDER BY l.ord
        LIMIT 1
    ) lim ON true
    WHERE s.state = 'pending' AND s.desired_state = 'running' AND s.force_requested_at IS NULL
        AND (sqlc.narg(only_id)::uuid IS NULL OR s.id = sqlc.narg(only_id)::uuid)
),
changed AS (
    SELECT v.id, v.kind, v.message, v.depends_on, v.limit_scope
    FROM verdicts v
    LEFT JOIN session_wait_reasons w ON w.session_id = v.id
    WHERE (v.kind IS NOT NULL AND (w.kind, w.message, w.depends_on, w.limit_scope)
            IS DISTINCT FROM (v.kind, v.message, v.depends_on, v.limit_scope))
        OR (v.kind IS NULL AND (w.kind IN ('dependency', 'dependency_failed', 'start_time', 'session_limit')
            OR (w.kind = 'no_agent' AND w.message = sqlc.arg(no_capacity_message)::text)))
    ORDER BY v.tier DESC, v.created_at, v.id
    LIMIT @lim
),
held_dependencies AS (
    SELECT ds.id
    FROM sessions ds
    WHERE ds.id IN (SELECT c.depends_on FROM changed c)
    FOR KEY SHARE SKIP LOCKED
),
locked AS (
    SELECT s.id
    FROM sessions s
    WHERE s.id IN (SELECT c.id FROM changed c) AND s.state = 'pending' AND s.desired_state = 'running'
    FOR NO KEY UPDATE SKIP LOCKED
),
cleared AS (
    DELETE FROM session_wait_reasons w
    USING changed c
    JOIN locked l ON l.id = c.id
    WHERE w.session_id = c.id AND c.kind IS NULL
)
INSERT INTO session_wait_reasons (session_id, kind, message, depends_on, limit_scope, updated_at)
SELECT c.id, c.kind, c.message, c.depends_on, c.limit_scope, now()
FROM changed c
JOIN locked l ON l.id = c.id
WHERE c.kind IS NOT NULL AND (c.depends_on IS NULL OR c.depends_on IN (SELECT h.id FROM held_dependencies h))
ON CONFLICT (session_id) DO UPDATE
SET kind = excluded.kind, message = excluded.message, depends_on = excluded.depends_on,
    limit_scope = excluded.limit_scope, updated_at = excluded.updated_at;

-- name: WriteWaitReason :exec
-- Writes the reason the placement or the GPU scan found for at most @lim of the sessions of ids
-- whose reason differs. A session another transaction holds is skipped, and one that left pending
-- is not written.
WITH changed AS (
    SELECT t.id
    FROM unnest(@ids::uuid[]) AS t(id)
    LEFT JOIN session_wait_reasons w ON w.session_id = t.id
    WHERE (w.kind, w.message, w.depends_on, w.limit_scope)
        IS DISTINCT FROM (sqlc.arg(kind)::text, sqlc.arg(message)::text, NULL::uuid, sqlc.narg(limit_scope)::text)
    LIMIT @lim
),
locked AS (
    SELECT s.id
    FROM sessions s
    WHERE s.id IN (SELECT c.id FROM changed c) AND s.state = 'pending' AND s.desired_state = 'running'
    FOR NO KEY UPDATE SKIP LOCKED
)
INSERT INTO session_wait_reasons (session_id, kind, message, limit_scope, updated_at)
SELECT l.id, sqlc.arg(kind)::text, sqlc.arg(message)::text, sqlc.narg(limit_scope)::text, now()
FROM locked l
ON CONFLICT (session_id) DO UPDATE
SET kind = excluded.kind, message = excluded.message, depends_on = NULL,
    limit_scope = excluded.limit_scope, updated_at = excluded.updated_at;

-- name: DeleteWaitReasons :exec
-- The sessions of ids left pending.
DELETE FROM session_wait_reasons WHERE session_id = ANY(@ids::uuid[]);

-- name: AllKernelsCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL
        AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current)
        AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state <> @kernel_state::text)
        AND (NOT @without_failed::bool OR NOT EXISTS (SELECT 1 FROM kernels k JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id WHERE k.session_id = s.id AND k.is_current AND o.observed_state = 'failed'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: AnyKernelTerminatedCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: AnyKernelFailedCandidates :many
-- A session with a kernel observed failed, a user directory of its user in a vfolder it mounts failed, its own network failed, or in preparing or creating for longer than the wait timeout (zero: no timeout).
-- The timeout does not take a session whose current kernels, at least one, are all in next_kernel_state.
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
        AND (
            EXISTS (SELECT 1 FROM kernels k JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id WHERE k.session_id = s.id AND k.is_current AND o.observed_state = 'failed')
            OR EXISTS (SELECT 1 FROM kernel_groups g JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id JOIN vfolder_user_directories d ON d.vfolder_id = m.vfolder_id AND d.user_id = s.user_id WHERE g.session_id = s.id AND d.state = 'failed')
            OR EXISTS (SELECT 1 FROM networks n WHERE n.owner_session_id = s.id AND n.state = 'failed')
            OR (sqlc.arg(wait_timeout_seconds)::float8 > 0 AND s.state_changed_at + sqlc.arg(wait_timeout_seconds)::float8 * interval '1 second' < now()
                AND NOT (EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current)
                    AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state <> @next_kernel_state::text)))
        )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: ExpiredBatchCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
        AND (s.session_type = 'batch' AND s.started_at IS NOT NULL AND s.batch_timeout_sec IS NOT NULL AND s.started_at + s.batch_timeout_sec * interval '1 second' <= now())
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: IdleExpiredCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = @from_state AND s.desired_state = @desired_state
    AND s.force_requested_at IS NULL AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
        AND NOT (s.session_type = 'batch' AND s.started_at IS NOT NULL AND s.batch_timeout_sec IS NOT NULL AND s.started_at + s.batch_timeout_sec * interval '1 second' <= now())
        AND EXISTS (SELECT 1 FROM session_idle_checks c WHERE c.session_id = s.id AND c.last_status = 'idle_expired')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: LockSessions :many
-- The rows of ids in from_state with desired_state. The conditions of the transition that read
-- other tables run in later statements, so a wait for this lock does not leave them as of
-- before it.
SELECT s.id, s.session_type, s.cluster_mode, s.agent_selection_policy, s.tier, s.created_at,
    s.resource_group_id, s.project_id, s.user_id, s.requested_starts_at
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND s.state = @from_state AND s.desired_state = @desired_state
    AND ((@forced::bool AND s.force_requested_at IS NOT NULL) OR (NOT @forced::bool AND s.force_requested_at IS NULL))
ORDER BY s.id
FOR UPDATE OF s;

-- name: DependenciesSucceeded :many
-- The sessions of ids whose dependencies have all terminated in success, one with none included.
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[])
    AND NOT EXISTS (
        SELECT 1
        FROM session_dependencies dep
        JOIN sessions ds ON ds.id = dep.depends_on
        WHERE dep.session_id = s.id AND (ds.state <> 'terminated' OR ds.result <> 'success')
    );

-- name: AllKernelsHold :many
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current)
        AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state <> @kernel_state::text)
        AND (NOT @without_failed::bool OR NOT EXISTS (SELECT 1 FROM kernels k JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id WHERE k.session_id = s.id AND k.is_current AND o.observed_state = 'failed'));

-- name: AnyKernelTerminated :many
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated');

-- name: AnyKernelFailed :many
-- The condition of AnyKernelFailedCandidates.
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
    AND (
        EXISTS (SELECT 1 FROM kernels k JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id WHERE k.session_id = s.id AND k.is_current AND o.observed_state = 'failed')
        OR EXISTS (SELECT 1 FROM kernel_groups g JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id JOIN vfolder_user_directories d ON d.vfolder_id = m.vfolder_id AND d.user_id = s.user_id WHERE g.session_id = s.id AND d.state = 'failed')
        OR EXISTS (SELECT 1 FROM networks n WHERE n.owner_session_id = s.id AND n.state = 'failed')
        OR (sqlc.arg(wait_timeout_seconds)::float8 > 0 AND s.state_changed_at + sqlc.arg(wait_timeout_seconds)::float8 * interval '1 second' < now()
            AND NOT (EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current)
                AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state <> @next_kernel_state::text)))
    );

-- name: ExpiredBatch :many
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
    AND (s.session_type = 'batch' AND s.started_at IS NOT NULL AND s.batch_timeout_sec IS NOT NULL AND s.started_at + s.batch_timeout_sec * interval '1 second' <= now());

-- name: IdleExpired :many
SELECT s.id
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND NOT EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminated')
    AND NOT (s.session_type = 'batch' AND s.started_at IS NOT NULL AND s.batch_timeout_sec IS NOT NULL AND s.started_at + s.batch_timeout_sec * interval '1 second' <= now())
    AND EXISTS (SELECT 1 FROM session_idle_checks c WHERE c.session_id = s.id AND c.last_status = 'idle_expired');

-- name: MoveSessions :many
UPDATE sessions s
SET state = @to_state::text,
    state_changed_at = now(),
    updated_at = now(),
    started_at = CASE WHEN @mark_started::bool THEN now() WHEN @clear_started::bool THEN NULL ELSE s.started_at END,
    terminated_at = CASE WHEN @to_state::text IN ('terminated', 'cancelled') THEN now() ELSE s.terminated_at END,
    result = CASE WHEN @result::text = '' THEN s.result ELSE @result::text END
WHERE s.id = ANY(@ids::uuid[]) AND s.state = @from_state AND s.desired_state = @desired_state
RETURNING s.id;

-- name: MarkBatchResult :exec
-- The result of a batch session is the exit code of its main kernel.
UPDATE sessions s
SET result = CASE WHEN k.exit_code = 0 THEN 'success' ELSE 'failure' END
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE s.id = ANY(@ids::uuid[]) AND s.session_type = 'batch' AND k.session_id = s.id AND k.is_current
    AND g.role = 'main' AND k.local_rank = 0;

-- name: SessionKernels :many
SELECT k.id, k.session_id, k.state, k.agent_id
FROM kernels k
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current
ORDER BY k.session_id, k.local_rank, k.id;

-- name: MoveKernels :many
WITH old AS (
    SELECT k.id, k.state
    FROM kernels k
    WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current AND k.state = ANY(@from_states::text[])
    ORDER BY k.id
    FOR UPDATE
)
UPDATE kernels k
SET state = @to_state::text,
    state_changed_at = now(),
    updated_at = now(),
    terminated_at = CASE WHEN @to_state::text IN ('terminated', 'cancelled') THEN now() ELSE k.terminated_at END
FROM old
WHERE k.id = old.id
RETURNING k.id, old.state AS from_state;

-- name: LockSessionKernels :many
-- The current kernels of the sessions, locked in the order of their ids.
SELECT k.id
FROM kernels k
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current
ORDER BY k.id
FOR UPDATE;

-- name: UnknownAgentKernels :many
-- The kernels of ids whose runtime reports an agent that does not exist or is not an id.
SELECT k.id
FROM kernels k
JOIN runtime_objects o ON o.external_kind = 'kernel' AND o.external_id = k.id::text
WHERE k.id = ANY(@ids::uuid[]) AND o.observed_state = 'running' AND o.observed->>'agent_id' IS NOT NULL
    AND NOT EXISTS (
        SELECT 1 FROM agents ag
        WHERE o.observed->>'agent_id' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
            AND ag.id = CASE WHEN o.observed->>'agent_id' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN (o.observed->>'agent_id')::uuid END
    );

-- name: FailedReasons :many
-- The reason a runtime gave up on a kernel, for the history row of the session.
SELECT k.session_id, COALESCE(o.observed->>'error_code', '')::text AS error_code, COALESCE(o.observed->>'message', '')::text AS message
FROM kernels k
JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current AND o.observed_state = 'failed'
ORDER BY k.session_id, k.local_rank, k.id;

-- name: UserDirectoryFailedReasons :many
-- The reason the user directory of the user of a session failed in a vfolder the session mounts, for the history row of the session.
SELECT g.session_id, d.vfolder_id, COALESCE(o.observed->>'code', d.failure_code, '')::text AS error_code, COALESCE(o.observed->>'message', '')::text AS message
FROM sessions s
JOIN kernel_groups g ON g.session_id = s.id
JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
JOIN vfolder_user_directories d ON d.vfolder_id = m.vfolder_id AND d.user_id = s.user_id AND d.state = 'failed'
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text
WHERE s.id = ANY(@session_ids::uuid[])
ORDER BY g.session_id, d.vfolder_id;

-- name: ScheduleKernels :many
-- The pending kernels of the sessions, in the order the placement takes them, with their GPU
-- request. The shape is what else of the kernel and of its session decides which agents
-- FindAgents returns, so kernels of one shape and one GPU request are looked up once.
SELECT k.session_id, k.id, g.cuda_devices,
    COALESCE(g.device_model_id, '00000000-0000-0000-0000-000000000000')::uuid AS model_id,
    COALESCE((SELECT al.requested FROM resource_allocations al
        JOIN resource_slot_types t ON t.id = al.resource_slot_type_id AND t.slot_name = 'cuda.mem'
        WHERE al.kernel_id = k.id AND al.freed_at IS NULL), 0)::text AS cuda_memory,
    concat_ws('|',
        g.architecture,
        (SELECT string_agg(al.resource_slot_type_id::text || '=' || al.requested::text, ',' ORDER BY al.resource_slot_type_id)
            FROM resource_allocations al
            JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
            WHERE al.kernel_id = k.id AND al.freed_at IS NULL AND NOT (g.cuda_devices > 0 AND t.slot_name = 'cuda.mem')),
        (SELECT string_agg(d.agent_id::text, ',' ORDER BY d.agent_id) FROM session_agent_relations d WHERE d.session_id = k.session_id)
    )::text AS shape
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current AND k.state = 'pending'
ORDER BY k.session_id, k.local_rank, k.id;

-- name: NetworkFailedReasons :many
-- The sessions whose own network failed, for the history row of the session.
SELECT n.owner_session_id AS session_id, n.id AS network_id
FROM networks n
WHERE n.owner_session_id = ANY(@session_ids::uuid[]) AND n.state = 'failed'
ORDER BY n.owner_session_id;

-- name: UserDirectoryWaits :many
-- The vfolders whose user directory the user of a session waits for, for the history row of a session that failed by the wait timeout.
SELECT DISTINCT g.session_id, d.vfolder_id
FROM sessions s
JOIN kernel_groups g ON g.session_id = s.id
JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
JOIN vfolder_user_directories d ON d.vfolder_id = m.vfolder_id AND d.user_id = s.user_id AND d.state = 'creating'
WHERE s.id = ANY(@session_ids::uuid[])
ORDER BY g.session_id, d.vfolder_id;

-- name: WaitReasons :many
-- The reason a kernel waits in preparation or in start, for the history row of a session that
-- failed by the wait timeout.
SELECT k.session_id, COALESCE(o.observed->>'wait_reason', '')::text AS wait_reason
FROM kernels k
JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current AND COALESCE(o.observed->>'wait_reason', '') <> ''
ORDER BY k.session_id, k.local_rank, k.id;

-- name: FreeAllocations :exec
-- Marks the allocations of the kernels freed and takes the quantities they held off the agent
-- of the kernel, once: a freed allocation is not freed again.
WITH freed AS (
    UPDATE resource_allocations a
    SET freed_at = now()
    FROM kernels k
    WHERE a.kernel_id = k.id AND a.kernel_id = ANY(@kernel_ids::uuid[]) AND a.freed_at IS NULL
    RETURNING k.agent_id, a.resource_slot_type_id, a.prereserved, a.reserved, COALESCE(a.used, 0) AS used
)
UPDATE agent_resources r
SET prereserved = r.prereserved - t.prereserved,
    reserved = r.reserved - t.reserved,
    used = r.used - t.used,
    updated_at = now()
FROM (
    SELECT f.agent_id, f.resource_slot_type_id,
        sum(f.prereserved) AS prereserved, sum(f.reserved) AS reserved, sum(f.used) AS used
    FROM freed f
    WHERE f.agent_id IS NOT NULL
    GROUP BY f.agent_id, f.resource_slot_type_id
) t
WHERE r.agent_id = t.agent_id AND r.resource_slot_type_id = t.resource_slot_type_id;

-- name: LockScheduler :exec
-- Serializes the placements: one transaction places at a time.
SELECT pg_advisory_xact_lock(hashtextextended(@name::text, 0));

-- name: LockAgent :one
-- The agent FindAgents picked, locked until the commit. The shared lock conflicts with a move of
-- the agent and with a change of schedulable, and not with a foreign key check. After a wait it
-- returns the row as committed.
SELECT resource_group_id, schedulable, agent_label_selected(agents.resource_group_id, agents.execution_environment_id, agents.node_label_value) AS selected
FROM agents WHERE id = @id FOR SHARE;

-- name: ReserveAllocations :one
-- Reserves the requested quantity of each kernel on its agent, once, and sets requested to the
-- reserved quantity, so the limits count what the kernel holds: an allocation that has
-- a reserved_at is not reserved again. A kernel group that asks for whole devices reserves, on
-- cuda.mem, the memory of one device the placement recorded on the kernel times the number of
-- devices.
-- An agent whose free quantity does not cover what the kernels ask of a slot reserves nothing
-- for that slot, so the returned count of reserved allocations is below the expected one.
WITH asg AS (
    SELECT unnest(@kernel_ids::uuid[]) AS kernel_id, unnest(@agent_ids::uuid[]) AS agent_id
),
want AS (
    SELECT a.id AS allocation_id, asg.agent_id, a.resource_slot_type_id,
        CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN g.cuda_devices * k.device_memory ELSE a.requested END AS quantity
    FROM resource_allocations a
    JOIN asg ON a.kernel_id = asg.kernel_id
    JOIN kernels k ON k.id = a.kernel_id
    JOIN kernel_groups g ON g.id = k.kernel_group_id
    JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
    WHERE a.freed_at IS NULL AND a.reserved_at IS NULL
),
fit AS (
    SELECT w.agent_id, w.resource_slot_type_id, sum(w.quantity) AS quantity
    FROM want w
    GROUP BY w.agent_id, w.resource_slot_type_id
),
room AS (
    SELECT f.agent_id, f.resource_slot_type_id, f.quantity
    FROM fit f
    LEFT JOIN agent_resources r ON r.agent_id = f.agent_id AND r.resource_slot_type_id = f.resource_slot_type_id
    WHERE COALESCE(r.capacity - r.prereserved - r.reserved - r.used, 0) >= f.quantity
),
upd AS (
    UPDATE resource_allocations a
    SET requested = w.quantity, reserved = w.quantity, prereserved = 0, reserved_at = now()
    FROM want w
    JOIN room g ON g.agent_id = w.agent_id AND g.resource_slot_type_id = w.resource_slot_type_id
    WHERE a.id = w.allocation_id
    RETURNING a.id
),
agent_upd AS (
    UPDATE agent_resources r
    SET reserved = r.reserved + g.quantity, updated_at = now()
    FROM room g
    WHERE r.agent_id = g.agent_id AND r.resource_slot_type_id = g.resource_slot_type_id
    RETURNING r.id
)
SELECT (SELECT count(*) FROM want)::bigint AS expected, (SELECT count(*) FROM upd)::bigint AS reserved;

-- name: AssignKernels :many
UPDATE kernels k
SET agent_id = t.agent_id, state = 'preparing', state_changed_at = now(), updated_at = now()
FROM (
    SELECT unnest(@kernel_ids::uuid[]) AS kernel_id, unnest(@agent_ids::uuid[]) AS agent_id
) t
WHERE k.id = t.kernel_id AND k.is_current AND k.state = 'pending'
RETURNING k.id;

-- name: FindAgents :many
-- The agents of the resource group whose free quantity covers the requested quantity of the
-- kernels, a designated agent first, at most max_agents of them (all with NULL), each with its
-- free cuda.mem. placed_kernel_ids and placed_agent_ids are kernels placed on agents and not
-- reserved yet, whose quantities count as taken; a placement reserves each kernel and gives none.
-- A strict policy takes only the designated agents. The GPU devices and the
-- cuda.mem of whole devices are not looked at: the placement picks among these by the devices of
-- each (domain/gpufit).
SELECT a.id,
    COALESCE((SELECT r.capacity - r.prereserved - r.reserved - r.used FROM agent_resources r
        JOIN resource_slot_types t ON t.id = r.resource_slot_type_id AND t.slot_name = 'cuda.mem'
        WHERE r.agent_id = a.id), 0)::text AS free_cuda_memory
FROM agents a
WHERE a.resource_group_id = @resource_group_id AND a.schedulable
    AND agent_label_selected(a.resource_group_id, a.execution_environment_id, a.node_label_value)
    -- The alive agents are read once, whatever the planner expects of their number: IS TRUE keeps
    -- the subquery from becoming a join that reads runtime_objects again for each agent.
    AND (a.id IN (SELECT o.target_id FROM runtime_objects o WHERE o.target_type = 'agent' AND o.observed_state = 'alive')) IS TRUE
    AND NOT EXISTS (
        SELECT 1
        FROM kernels k
        JOIN kernel_groups g ON g.id = k.kernel_group_id
        WHERE k.id = ANY(@kernel_ids::uuid[]) AND g.architecture IS NOT NULL AND g.architecture <> a.architecture
    )
    AND (
        NOT @strict::bool
        OR NOT EXISTS (SELECT 1 FROM session_agent_relations d WHERE d.session_id = @session_id)
        OR EXISTS (SELECT 1 FROM session_agent_relations d WHERE d.session_id = @session_id AND d.agent_id = a.id)
    )
    AND NOT EXISTS (
        SELECT 1
        FROM (
            -- The cuda.mem of whole devices follows the device the placement chooses.
            SELECT al.resource_slot_type_id,
                sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN 0 ELSE al.requested END) AS demand
            FROM resource_allocations al
            JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
            JOIN kernels k ON k.id = al.kernel_id
            JOIN kernel_groups g ON g.id = k.kernel_group_id
            WHERE al.kernel_id = ANY(@kernel_ids::uuid[]) AND al.freed_at IS NULL
            GROUP BY al.resource_slot_type_id
        ) d
        LEFT JOIN agent_resources r ON r.agent_id = a.id AND r.resource_slot_type_id = d.resource_slot_type_id
        WHERE COALESCE(r.capacity - r.prereserved - r.reserved - r.used, 0)
            - COALESCE((SELECT sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN 0 ELSE al.requested END)
                FROM (SELECT unnest(@placed_kernel_ids::uuid[]) AS kernel_id, unnest(@placed_agent_ids::uuid[]) AS agent_id) p
                JOIN kernels k ON k.id = p.kernel_id
                JOIN kernel_groups g ON g.id = k.kernel_group_id
                JOIN resource_allocations al ON al.kernel_id = p.kernel_id AND al.freed_at IS NULL AND al.resource_slot_type_id = d.resource_slot_type_id
                JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
                WHERE p.agent_id = a.id), 0) < d.demand
    )
ORDER BY EXISTS (SELECT 1 FROM session_agent_relations d WHERE d.session_id = @session_id AND d.agent_id = a.id) DESC, a.id
LIMIT sqlc.narg(max_agents)::integer;


-- name: KernelGPURequests :many
-- The GPU each kernel asks for: the whole devices of its group or the cuda.mem, and the device
-- model its group chose, the nil id for none.
SELECT k.id, g.cuda_devices,
    COALESCE(g.device_model_id, '00000000-0000-0000-0000-000000000000')::uuid AS model_id,
    COALESCE((SELECT al.requested FROM resource_allocations al
        JOIN resource_slot_types t ON t.id = al.resource_slot_type_id AND t.slot_name = 'cuda.mem'
        WHERE al.kernel_id = k.id AND al.freed_at IS NULL), 0)::text AS cuda_memory
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.id = ANY(@kernel_ids::uuid[]);

-- name: PlaceKernels :execrows
-- Records the agent and the GPU chosen for each pending kernel before the reservation: the reads
-- of the devices and of the limits see them. A nil device_model_id is a device with no model
-- name.
UPDATE kernels k
SET agent_id = t.agent_id, device_model_id = NULLIF(t.device_model_id, '00000000-0000-0000-0000-000000000000'),
    device_memory = t.device_memory::numeric, updated_at = now()
FROM (
    SELECT unnest(@kernel_ids::uuid[]) AS kernel_id, unnest(@agent_ids::uuid[]) AS agent_id,
        unnest(@device_model_ids::uuid[]) AS device_model_id, unnest(@device_memories::text[]) AS device_memory
) t
WHERE k.id = t.kernel_id AND k.is_current AND k.state = 'pending';

-- name: ApplicablePolicies :many
-- The resource policies of the owner, the project and the domain of a session: the one of
-- the target (every resource group together) and the one of its connection to the resource
-- group.
SELECT 'user'::text AS scope, false AS per_group, u.id AS scope_id, u.resource_policy_id AS policy_id
FROM users u
WHERE u.id = sqlc.narg(user_id)::uuid AND u.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'user', true, a.user_id, a.resource_policy_id
FROM user_resource_group_assignments a
WHERE a.user_id = sqlc.narg(user_id)::uuid AND a.resource_group_id = @resource_group_id AND a.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'project', false, p.id, p.resource_policy_id
FROM projects p
WHERE p.id = @project_id AND p.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'project', true, a.project_id, a.resource_policy_id
FROM project_resource_group_assignments a
WHERE a.project_id = @project_id AND a.resource_group_id = @resource_group_id AND a.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'domain', false, d.id, d.resource_policy_id
FROM domains d
JOIN projects p ON p.domain_id = d.id
WHERE p.id = @project_id AND d.resource_policy_id IS NOT NULL
UNION ALL
SELECT 'domain', true, a.domain_id, a.resource_policy_id
FROM domain_resource_group_assignments a
JOIN projects p ON p.domain_id = a.domain_id
WHERE p.id = @project_id AND a.resource_group_id = @resource_group_id AND a.resource_policy_id IS NOT NULL;

-- name: UserExceeds :one
-- Whether the sessions of the scope that hold resources, with the session to schedule, go past
-- the limits of the policy: the number of concurrent sessions, and the first slot in the order
-- of the names whose total goes past its limit, with that limit; '' for none. The
-- limits count the sessions of one resource group when it is set, and every resource group
-- when it is not. replica_count and the replica slots are what the replicas without a session hold
-- (store/common/replicausage). The quantity of a kernel group that asks for whole devices is the device
-- memory recorded on the kernel times the devices, as ReserveAllocations settles it.
WITH asg AS (
    SELECT unnest(@kernel_ids::uuid[]) AS kernel_id
)
SELECT (p.max_concurrent_sessions IS NOT NULL AND (
        SELECT count(*) FROM sessions s WHERE s.user_id = @scope_id
                AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id)::uuid)
                AND s.state = ANY(@holding::text[])
    ) + @replica_count::bigint >= p.max_concurrent_sessions)::bool AS sessions_exceeded,
    COALESCE(b.slot_name, '')::text AS slot_name, COALESCE(b.quantity, '')::text AS quantity
FROM resource_policies p
LEFT JOIN LATERAL (
        SELECT st.slot_name, trim_scale(COALESCE(ps.quantity, 0))::text AS quantity
        FROM (
            SELECT al.resource_slot_type_id,
                sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN g.cuda_devices * k.device_memory ELSE al.requested END) AS demand
            FROM asg
            JOIN resource_allocations al ON al.kernel_id = asg.kernel_id AND al.freed_at IS NULL
            JOIN kernels k ON k.id = al.kernel_id
            JOIN kernel_groups g ON g.id = k.kernel_group_id
            JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
            GROUP BY al.resource_slot_type_id
            -- The demand of a replica group, which has no kernel.
            UNION ALL
            SELECT x.id, x.quantity::numeric
            FROM (SELECT unnest(@demand_slot_ids::uuid[]) AS id, unnest(@demand_quantities::text[]) AS quantity) x
        ) d
        JOIN resource_slot_types st ON st.id = d.resource_slot_type_id
        LEFT JOIN resource_policy_slots ps
            ON ps.resource_policy_id = p.id AND ps.resource_slot_type_id = d.resource_slot_type_id AND ps.limit_type = 'total'
        WHERE CASE
            WHEN ps.resource_policy_id IS NULL THEN p.default_for_unspecified = 'LIMITED' AND d.demand > 0
            WHEN ps.quantity IS NULL THEN false
            ELSE COALESCE((
                SELECT sum(a2.requested)
                FROM sessions s
                JOIN kernels k ON k.session_id = s.id AND k.is_current
                JOIN resource_allocations a2 ON a2.kernel_id = k.id AND a2.freed_at IS NULL
                WHERE s.user_id = @scope_id
                    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id)::uuid)
                    AND s.state = ANY(@holding::text[]) AND a2.resource_slot_type_id = d.resource_slot_type_id
            ), 0) + COALESCE((
                SELECT u.quantity::numeric
                FROM (SELECT unnest(@replica_slot_ids::uuid[]) AS id, unnest(@replica_quantities::text[]) AS quantity) u
                WHERE u.id = d.resource_slot_type_id
            ), 0) + d.demand > ps.quantity
        END
        ORDER BY st.slot_name
        LIMIT 1
) b ON true
WHERE p.id = @policy_id;

-- name: ProjectExceeds :one
-- Whether the sessions of the scope that hold resources, with the session to schedule, go past
-- the limits of the policy: the number of concurrent sessions, and the first slot in the order
-- of the names whose total goes past its limit, with that limit; '' for none. The
-- limits count the sessions of one resource group when it is set, and every resource group
-- when it is not. replica_count and the replica slots are what the replicas without a session hold
-- (store/common/replicausage). The quantity of a kernel group that asks for whole devices is the device
-- memory recorded on the kernel times the devices, as ReserveAllocations settles it.
WITH asg AS (
    SELECT unnest(@kernel_ids::uuid[]) AS kernel_id
)
SELECT (p.max_concurrent_sessions IS NOT NULL AND (
        SELECT count(*) FROM sessions s WHERE s.project_id = @scope_id
                AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id)::uuid)
                AND s.state = ANY(@holding::text[])
    ) + @replica_count::bigint >= p.max_concurrent_sessions)::bool AS sessions_exceeded,
    COALESCE(b.slot_name, '')::text AS slot_name, COALESCE(b.quantity, '')::text AS quantity
FROM resource_policies p
LEFT JOIN LATERAL (
        SELECT st.slot_name, trim_scale(COALESCE(ps.quantity, 0))::text AS quantity
        FROM (
            SELECT al.resource_slot_type_id,
                sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN g.cuda_devices * k.device_memory ELSE al.requested END) AS demand
            FROM asg
            JOIN resource_allocations al ON al.kernel_id = asg.kernel_id AND al.freed_at IS NULL
            JOIN kernels k ON k.id = al.kernel_id
            JOIN kernel_groups g ON g.id = k.kernel_group_id
            JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
            GROUP BY al.resource_slot_type_id
            -- The demand of a replica group, which has no kernel.
            UNION ALL
            SELECT x.id, x.quantity::numeric
            FROM (SELECT unnest(@demand_slot_ids::uuid[]) AS id, unnest(@demand_quantities::text[]) AS quantity) x
        ) d
        JOIN resource_slot_types st ON st.id = d.resource_slot_type_id
        LEFT JOIN resource_policy_slots ps
            ON ps.resource_policy_id = p.id AND ps.resource_slot_type_id = d.resource_slot_type_id AND ps.limit_type = 'total'
        WHERE CASE
            WHEN ps.resource_policy_id IS NULL THEN p.default_for_unspecified = 'LIMITED' AND d.demand > 0
            WHEN ps.quantity IS NULL THEN false
            ELSE COALESCE((
                SELECT sum(a2.requested)
                FROM sessions s
                JOIN kernels k ON k.session_id = s.id AND k.is_current
                JOIN resource_allocations a2 ON a2.kernel_id = k.id AND a2.freed_at IS NULL
                WHERE s.project_id = @scope_id
                    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id)::uuid)
                    AND s.state = ANY(@holding::text[]) AND a2.resource_slot_type_id = d.resource_slot_type_id
            ), 0) + COALESCE((
                SELECT u.quantity::numeric
                FROM (SELECT unnest(@replica_slot_ids::uuid[]) AS id, unnest(@replica_quantities::text[]) AS quantity) u
                WHERE u.id = d.resource_slot_type_id
            ), 0) + d.demand > ps.quantity
        END
        ORDER BY st.slot_name
        LIMIT 1
) b ON true
WHERE p.id = @policy_id;

-- name: DomainExceeds :one
-- Whether the sessions of the scope that hold resources, with the session to schedule, go past
-- the limits of the policy: the number of concurrent sessions, and the first slot in the order
-- of the names whose total goes past its limit, with that limit; '' for none. The
-- limits count the sessions of one resource group when it is set, and every resource group
-- when it is not. replica_count and the replica slots are what the replicas without a session hold
-- (store/common/replicausage). The quantity of a kernel group that asks for whole devices is the device
-- memory recorded on the kernel times the devices, as ReserveAllocations settles it.
WITH asg AS (
    SELECT unnest(@kernel_ids::uuid[]) AS kernel_id
)
SELECT (p.max_concurrent_sessions IS NOT NULL AND (
        SELECT count(*) FROM sessions s WHERE s.project_id IN (SELECT pr.id FROM projects pr WHERE pr.domain_id = @scope_id)
                AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id)::uuid)
                AND s.state = ANY(@holding::text[])
    ) + @replica_count::bigint >= p.max_concurrent_sessions)::bool AS sessions_exceeded,
    COALESCE(b.slot_name, '')::text AS slot_name, COALESCE(b.quantity, '')::text AS quantity
FROM resource_policies p
LEFT JOIN LATERAL (
        SELECT st.slot_name, trim_scale(COALESCE(ps.quantity, 0))::text AS quantity
        FROM (
            SELECT al.resource_slot_type_id,
                sum(CASE WHEN g.cuda_devices > 0 AND t.slot_name = 'cuda.mem' THEN g.cuda_devices * k.device_memory ELSE al.requested END) AS demand
            FROM asg
            JOIN resource_allocations al ON al.kernel_id = asg.kernel_id AND al.freed_at IS NULL
            JOIN kernels k ON k.id = al.kernel_id
            JOIN kernel_groups g ON g.id = k.kernel_group_id
            JOIN resource_slot_types t ON t.id = al.resource_slot_type_id
            GROUP BY al.resource_slot_type_id
            -- The demand of a replica group, which has no kernel.
            UNION ALL
            SELECT x.id, x.quantity::numeric
            FROM (SELECT unnest(@demand_slot_ids::uuid[]) AS id, unnest(@demand_quantities::text[]) AS quantity) x
        ) d
        JOIN resource_slot_types st ON st.id = d.resource_slot_type_id
        LEFT JOIN resource_policy_slots ps
            ON ps.resource_policy_id = p.id AND ps.resource_slot_type_id = d.resource_slot_type_id AND ps.limit_type = 'total'
        WHERE CASE
            WHEN ps.resource_policy_id IS NULL THEN p.default_for_unspecified = 'LIMITED' AND d.demand > 0
            WHEN ps.quantity IS NULL THEN false
            ELSE COALESCE((
                SELECT sum(a2.requested)
                FROM sessions s
                JOIN kernels k ON k.session_id = s.id AND k.is_current
                JOIN resource_allocations a2 ON a2.kernel_id = k.id AND a2.freed_at IS NULL
                WHERE s.project_id IN (SELECT pr.id FROM projects pr WHERE pr.domain_id = @scope_id)
                    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id)::uuid)
                    AND s.state = ANY(@holding::text[]) AND a2.resource_slot_type_id = d.resource_slot_type_id
            ), 0) + COALESCE((
                SELECT u.quantity::numeric
                FROM (SELECT unnest(@replica_slot_ids::uuid[]) AS id, unnest(@replica_quantities::text[]) AS quantity) u
                WHERE u.id = d.resource_slot_type_id
            ), 0) + d.demand > ps.quantity
        END
        ORDER BY st.slot_name
        LIMIT 1
) b ON true
WHERE p.id = @policy_id;

-- name: RetireKernels :many
UPDATE kernels k
SET is_current = false, updated_at = now()
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current
RETURNING k.id, k.session_id, k.kernel_group_id, k.cluster_idx;

-- name: InsertKernelsLike :many
INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, uid, main_gid, supplementary_gids, state, state_changed_at, updated_at)
SELECT k.session_id, k.kernel_group_id, k.cluster_idx, k.local_rank, k.cluster_hostname, k.uid, k.main_gid, k.supplementary_gids, 'pending', now(), now()
FROM kernels k
WHERE k.id = ANY(@old_ids::uuid[])
RETURNING id, session_id, kernel_group_id, cluster_idx;

-- name: CopyAllocations :exec
INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested)
SELECT t.new_id, a.resource_slot_type_id, a.requested
FROM (
    SELECT unnest(@new_ids::uuid[]) AS new_id, unnest(@old_ids::uuid[]) AS old_id
) t
JOIN resource_allocations a ON a.kernel_id = t.old_id;

-- name: KernelSpecs :many
-- The kernels of the sessions whose kernel is in @state with an agent, that the runtime has no
-- report of in @hidden_states.
SELECT k.id, k.session_id, k.agent_id, k.cluster_idx, k.local_rank, k.cluster_hostname, k.uid, k.main_gid, k.supplementary_gids,
    g.id AS kernel_group_id, g.role, g.replica_count, g.shmem, g.cuda_devices,
    COALESCE((SELECT min(d.memory) FROM agent_devices d
        WHERE d.agent_id = k.agent_id AND d.gone_at IS NULL), 0)::bigint AS cuda_device_memory,
    COALESCE(k.device_memory, 0)::bigint AS device_memory, (k.device_model_id IS NOT NULL)::bool AS has_device_model,
    ARRAY(SELECT m.driver FROM device_model_names m WHERE m.device_model_id = k.device_model_id
        ORDER BY m.driver, m.model_name)::text[] AS model_drivers,
    ARRAY(SELECT m.model_name FROM device_model_names m WHERE m.device_model_id = k.device_model_id
        ORDER BY m.driver, m.model_name)::text[] AS model_names,
    g.preopen_ports, g.bootstrap_script, g.startup_command, g.runs_image_command, g.image_command,
    ARRAY(SELECT dp.port FROM deployment_revision_ports dp
        WHERE hr.ports_declared AND dp.deployment_revision_id = dr.id
        ORDER BY dp.position)::integer[] AS revision_ports,
    -- The apps of a session are those of its main kernel.
    ARRAY(SELECT sa.name FROM session_apps sa
        WHERE g.role = 'main' AND k.local_rank = 0 AND sa.session_id = k.session_id
        ORDER BY sa.port, sa.name)::text[] AS app_names,
    ARRAY(SELECT sa.protocol FROM session_apps sa
        WHERE g.role = 'main' AND k.local_rank = 0 AND sa.session_id = k.session_id
        ORDER BY sa.port, sa.name)::text[] AS app_protocols,
    ARRAY(SELECT sa.port FROM session_apps sa
        WHERE g.role = 'main' AND k.local_rank = 0 AND sa.session_id = k.session_id
        ORDER BY sa.port, sa.name)::integer[] AS app_ports,
    -- The label an administrator set, or else the scanned one.
    COALESCE(CASE WHEN i.label_overrides ? 'ai.backend.runtime-path' THEN i.label_overrides->>'ai.backend.runtime-path'
        ELSE i.labels->>'ai.backend.runtime-path' END, '')::text AS runtime_path, s.session_type,
    COALESCE(g.image_name, i.name, '')::text AS image, COALESCE(g.architecture, i.architecture, '')::text AS architecture,
    COALESCE(n.registry_id, '00000000-0000-0000-0000-000000000000')::uuid AS registry_id,
    s.name AS session_name, s.cluster_mode, s.cluster_size, s.use_sudo, s.network_type, s.network_id, s.project_id,
    s.user_id, s.resource_group_id, p.domain_id,
    COALESCE((SELECT rp.deployment_id FROM replicas rp WHERE rp.id = s.replica_id), '00000000-0000-0000-0000-000000000000')::uuid AS deployment_id,
    a.execution_environment_id, COALESCE(e.node_label_key, '')::text AS node_label_key,
    ARRAY(SELECT v.value FROM resource_group_node_label_values v
        WHERE v.resource_group_id = s.resource_group_id AND v.execution_environment_id = a.execution_environment_id
        ORDER BY v.position)::text[] AS node_label_values,
    -- The agents of other resource groups whose node has a value this one selects: their label
    -- changed and they have not moved.
    COALESCE(e.name, '')::text AS environment_name,
    ARRAY(SELECT o.name FROM agents o
        JOIN resource_group_node_label_values v
            ON v.execution_environment_id = o.execution_environment_id AND v.value = o.node_label_value
        WHERE o.execution_environment_id = a.execution_environment_id AND v.resource_group_id = s.resource_group_id
            AND o.resource_group_id IS DISTINCT FROM s.resource_group_id
        ORDER BY o.name)::text[] AS other_group_agents,
    dr.health_check_port, dr.health_check_path, dr.health_check_interval, dr.health_check_max_retries,
    dr.health_check_initial_delay, dr.health_check_max_wait_time, dr.health_check_expected_status_code,
    dr.metrics_port, dr.metrics_path
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
LEFT JOIN agents a ON a.id = k.agent_id
LEFT JOIN execution_environments e ON e.id = a.execution_environment_id
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
LEFT JOIN images i ON i.id = g.image_id
LEFT JOIN container_registry_namespaces n ON n.id = i.namespace_id
-- The application of a replica is served by its main kernel.
LEFT JOIN replicas hr ON hr.id = s.replica_id AND g.role = 'main' AND k.local_rank = 0
LEFT JOIN deployment_revisions dr ON dr.id = hr.revision_id
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current AND k.state = @state AND k.agent_id IS NOT NULL
    AND NOT EXISTS (
        SELECT 1 FROM runtime_objects o
        WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = ANY(@hidden_states::text[])
    )
ORDER BY k.session_id, k.local_rank, k.id;

-- name: KernelEnvironments :many
-- The execution environment of the agent of each kernel of ids; a kernel with no agent or an
-- agent no environment reported has none. is_main is true for the main kernel of a run, the first
-- kernel of the role main; its local rank follows the order of the groups.
SELECT k.id, k.session_id, a.execution_environment_id,
    (k.cluster_idx = 1 AND EXISTS (SELECT 1 FROM kernel_groups g WHERE g.id = k.kernel_group_id AND g.role = 'main'))::bool AS is_main,
    (k.agent_id IS NULL)::bool AS no_agent
FROM kernels k
LEFT JOIN agents a ON a.id = k.agent_id
WHERE k.id = ANY(@ids::uuid[])
ORDER BY k.id;

-- name: KernelSlots :many
SELECT a.kernel_id::uuid AS kernel_id, t.slot_name, a.requested::text AS quantity
FROM resource_allocations a
JOIN resource_slot_types t ON t.id = a.resource_slot_type_id
WHERE a.kernel_id = ANY(@kernel_ids::uuid[])
ORDER BY a.kernel_id, t.slot_name;

-- name: KernelGroupEnviron :many
SELECT e.kernel_group_id, e.key, e.value
FROM kernel_group_environ e
WHERE e.kernel_group_id = ANY(@group_ids::uuid[])
ORDER BY e.kernel_group_id, e.key;

-- name: KernelGroupMounts :many
SELECT m.kernel_group_id, m.vfolder_id, v.storage_volume_id, v.relative_path, m.subpath, m.mount_destination, m.mount_perm,
    -- A `.local` vfolder of a project that is not personal, as in CreateKernelsCandidates.
    (v.name = '.local' AND COALESCE(p.type, 'personal') <> 'personal')::bool AS user_directory
FROM kernel_group_vfolder_mounts m
JOIN vfolders v ON v.id = m.vfolder_id
LEFT JOIN projects p ON p.id = v.project_id
WHERE m.kernel_group_id = ANY(@group_ids::uuid[])
ORDER BY m.kernel_group_id, m.mount_destination;

-- name: TerminatingKernels :many
SELECT k.id, k.session_id, a.execution_environment_id
FROM kernels k
LEFT JOIN agents a ON a.id = k.agent_id
WHERE k.session_id = ANY(@session_ids::uuid[]) AND k.is_current AND k.state = 'terminating'
    AND NOT EXISTS (
        SELECT 1 FROM runtime_objects o
        WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = 'terminated'
    )
ORDER BY k.session_id, k.id;

-- name: PrepareKernelsCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = 'preparing' AND NOT (s.id = ANY(@skip::uuid[]))
    AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'preparing' AND k.agent_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state IS NOT NULL))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: CreateKernelsCandidates :many
-- A creating session whose kernels are not requested yet, whose own network, if it has one, is ready, and that mounts no `.local` vfolder of a project whose user directory of the user is not ready.
SELECT s.id
FROM sessions s
WHERE s.state = 'creating' AND NOT (s.id = ANY(@skip::uuid[]))
    AND NOT EXISTS (
        SELECT 1
        FROM kernel_groups g
        JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
        JOIN vfolders v ON v.id = m.vfolder_id AND v.name = '.local'
        JOIN projects p ON p.id = v.project_id AND p.type <> 'personal'
        WHERE g.session_id = s.id
            AND NOT EXISTS (SELECT 1 FROM vfolder_user_directories d WHERE d.vfolder_id = v.id AND d.user_id = s.user_id AND d.state = 'ready'))
    AND NOT EXISTS (SELECT 1 FROM networks n WHERE n.owner_session_id = s.id AND n.state <> 'ready')
    AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'creating' AND k.agent_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state IN ('running', 'terminated', 'failed')))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: TerminateStoppingKernelsCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = 'stopping' AND NOT (s.id = ANY(@skip::uuid[]))
    AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminating'
        AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = 'terminated'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: TerminateTerminatingKernelsCandidates :many
SELECT s.id
FROM sessions s
WHERE s.state = 'terminating' AND NOT (s.id = ANY(@skip::uuid[]))
    AND EXISTS (SELECT 1 FROM kernels k WHERE k.session_id = s.id AND k.is_current AND k.state = 'terminating'
        AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = 'terminated'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY s.id
LIMIT @lim;

-- name: LastRows :many
-- The last row of the phase after the last state change of each target.
SELECT DISTINCT ON (h.target_id) h.target_id, h.result, h.from_state, h.to_state
FROM transition_history h
WHERE h.target_type = @target_type AND h.target_id = ANY(@ids::uuid[]) AND h.category = 'state'
    AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
ORDER BY h.target_id, h.created_at DESC, h.id DESC;

-- name: ObservedCandidates :many
SELECT k.id
FROM kernels k
WHERE k.is_current AND k.state = @from_state AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = @observed::text)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = k.id AND h.target_type = 'kernel' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = k.state AND l.to_state = k.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY k.id
LIMIT @lim;

-- name: EndedCandidates :many
SELECT k.id
FROM kernels k
WHERE k.is_current AND k.state = @from_state AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state IS DISTINCT FROM 'terminated')
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = k.id AND h.target_type = 'kernel' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = k.state AND l.to_state = k.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY k.id
LIMIT @lim;

-- name: ObserveCandidates :many
-- A kernel observed failed is observed again only while it is terminating, so its end is confirmed.
SELECT k.id
FROM kernels k
WHERE k.is_current AND k.state = @from_state AND NOT (k.id = ANY(@skip::uuid[]))
    AND EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text)
    AND (k.state = 'terminating'
        OR NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = 'failed'))
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = k.id AND h.target_type = 'kernel' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = k.state AND l.to_state = k.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY k.id
LIMIT @lim;

-- name: ReleaseCandidates :many
-- The terminated kernels whose release is not recorded: the runtime may still hold what the kernel
-- left (a finished Pod or Job, its claim and its environ Secret), because no termination request
-- reached it, or what its run left. A current kernel is released once its session stops or ends.
-- The main kernel of a run is left out while another kernel of the run is not released: its
-- release releases the run too. The kernels of a run are those of the session created together
-- (the create, or one restart or start). While a log data source is
-- registered, a kernel that ended on its own is left out until grace_seconds after it ended, so the
-- collector reads the last lines of its Pod. It ended on its own when its session still desires
-- running (a sibling that ended moved it to terminating, and no request was sent as it was observed
-- terminated) or its history row moves it from creating or running, and no force termination was
-- requested before it ended.
SELECT k.id
FROM kernels k
JOIN sessions s ON s.id = k.session_id
WHERE k.state = 'terminated' AND k.released_at IS NULL AND NOT (k.id = ANY(@skip::uuid[]))
    AND (NOT k.is_current OR s.state IN ('stopping', 'stopped', 'terminating', 'terminated', 'cancelled'))
    AND NOT (
        k.cluster_idx = 1 AND EXISTS (SELECT 1 FROM kernel_groups g WHERE g.id = k.kernel_group_id AND g.role = 'main')
        AND EXISTS (
            SELECT 1 FROM kernels o
            WHERE o.session_id = k.session_id AND o.created_at = k.created_at AND o.id <> k.id
                AND o.state <> 'cancelled' AND (o.state <> 'terminated' OR o.released_at IS NULL)
        )
    )
    AND NOT COALESCE(
        k.terminated_at + sqlc.arg(grace_seconds)::float8 * interval '1 second' > now()
        AND (s.force_requested_at IS NULL OR s.force_requested_at > k.terminated_at)
        AND EXISTS (SELECT 1 FROM data_sources d WHERE d.signal = 'log')
        AND (s.desired_state = 'running' OR EXISTS (
            SELECT 1 FROM transition_history e
            WHERE e.target_id = k.id AND e.target_type = 'kernel' AND e.category = 'state'
                AND e.from_state IN ('creating', 'running') AND e.to_state = 'terminated'
        )), false)
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = k.id AND h.target_type = 'kernel' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = k.state AND l.to_state = k.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
ORDER BY k.id
LIMIT @lim;

-- name: MarkReleased :exec
UPDATE kernels SET released_at = now() WHERE id = ANY(@ids::uuid[]) AND released_at IS NULL;

-- name: MarkTerminationReleased :exec
-- Records the release of the kernels whose termination was requested, except the main kernel of a
-- run, which is released with the run.
UPDATE kernels k SET released_at = now()
WHERE k.id = ANY(@ids::uuid[]) AND k.released_at IS NULL
    AND NOT (k.cluster_idx = 1 AND EXISTS (SELECT 1 FROM kernel_groups g WHERE g.id = k.kernel_group_id AND g.role = 'main'));

-- name: RequestOwnedNetworkPurge :many
-- Requests the purge of the network each session of ids owns. A network whose purge is requested
-- stays.
UPDATE networks n
SET desired_state = 'purged', updated_at = now()
WHERE n.owner_session_id = ANY(@ids::uuid[]) AND n.desired_state IS NULL
RETURNING n.id;

-- name: LockKernels :many
SELECT k.id, k.session_id
FROM kernels k
WHERE k.id = ANY(@ids::uuid[]) AND k.is_current AND k.state = @from_state
ORDER BY k.id
FOR UPDATE OF k;

-- name: ObservedKernels :many
-- The kernels of ids whose runtime object is in the observed state.
SELECT k.id
FROM kernels k
JOIN runtime_objects o ON o.external_kind = 'kernel' AND o.external_id = k.id::text
WHERE k.id = ANY(@ids::uuid[]) AND o.observed_state = @observed::text;

-- name: UnobservedKernels :many
-- The kernels of ids with no runtime object that is not terminated: nothing is left to wait for.
SELECT k.id
FROM kernels k
WHERE k.id = ANY(@ids::uuid[])
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state IS DISTINCT FROM 'terminated');

-- name: MoveKernelsByID :many
WITH old AS (
    SELECT k.id, k.state
    FROM kernels k
    WHERE k.id = ANY(@ids::uuid[]) AND k.is_current AND k.state = @from_state
    ORDER BY k.id
    FOR UPDATE
)
UPDATE kernels k
SET state = @to_state::text,
    state_changed_at = now(),
    updated_at = now()
FROM old
WHERE k.id = old.id
RETURNING k.id, k.session_id;

-- name: RunAllocations :exec
-- Moves the reserved quantity of the running kernels to used. The kernel runs on the agent the
-- runtime reports, which may not be the agent it was placed on: the reserved quantity leaves
-- the placed agent and the used quantity goes to the agent it runs on, past its capacity if
-- need be.
WITH src AS (
    SELECT k.id AS kernel_id, k.agent_id AS placed, COALESCE((o.observed->>'agent_id')::uuid, k.agent_id) AS actual
    FROM kernels k
    JOIN runtime_objects o ON o.external_kind = 'kernel' AND o.external_id = k.id::text
    WHERE k.id = ANY(@kernel_ids::uuid[]) AND k.state = 'creating' AND o.observed_state = 'running'
),
upd AS (
    UPDATE resource_allocations a
    SET used = a.reserved, used_at = now(), reserved = 0
    FROM src
    WHERE a.kernel_id = src.kernel_id AND a.freed_at IS NULL AND a.used_at IS NULL
    RETURNING src.placed, src.actual, a.resource_slot_type_id, a.used AS quantity
),
deltas AS (
    SELECT d.agent_id, d.resource_slot_type_id, sum(d.reserved) AS reserved, sum(d.used) AS used
    FROM (
        SELECT u.placed AS agent_id, u.resource_slot_type_id, -u.quantity AS reserved, 0::numeric AS used
        FROM upd u
        WHERE u.placed IS NOT NULL
        UNION ALL
        SELECT u.actual, u.resource_slot_type_id, 0::numeric, u.quantity
        FROM upd u
        WHERE u.actual IS NOT NULL
    ) d
    GROUP BY d.agent_id, d.resource_slot_type_id
)
UPDATE agent_resources r
SET reserved = r.reserved + d.reserved, used = r.used + d.used, updated_at = now()
FROM deltas d
WHERE r.agent_id = d.agent_id AND r.resource_slot_type_id = d.resource_slot_type_id;

-- name: RunKernels :many
UPDATE kernels k
SET state = 'running', state_changed_at = now(), started_at = now(), last_observed_at = now(), updated_at = now(),
    agent_id = COALESCE((o.observed->>'agent_id')::uuid, k.agent_id)
FROM runtime_objects o
WHERE o.external_kind = 'kernel' AND o.external_id = k.id::text AND o.observed_state = 'running'
    AND k.id = ANY(@ids::uuid[]) AND k.is_current AND k.state = 'creating'
RETURNING k.id, k.session_id;

-- name: EndKernels :many
-- The kernels of ids that ended: the exit code and the result come from the report.
WITH old AS (
    SELECT k.id, k.state
    FROM kernels k
    WHERE k.id = ANY(@ids::uuid[]) AND k.is_current AND k.state = @from_state
    ORDER BY k.id
    FOR UPDATE
)
UPDATE kernels k
SET state = 'terminated', state_changed_at = now(), terminated_at = now(), updated_at = now(),
    exit_code = (o.observed->>'exit_code')::int,
    result = CASE
        WHEN (o.observed->>'exit_code') IS NULL THEN k.result
        WHEN (o.observed->>'exit_code')::int = 0 THEN 'success'
        ELSE 'failure'
    END
FROM old
LEFT JOIN runtime_objects o ON o.external_kind = 'kernel' AND o.external_id = old.id::text
WHERE k.id = old.id
RETURNING k.id, k.session_id;

-- name: RegisterKernelObjects :exec
INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
SELECT 'kernel', k.id::text, 'kernel', k.id
FROM kernels k
WHERE k.id = ANY(@kernel_ids::uuid[])
ON CONFLICT (external_kind, external_id) DO NOTHING;

-- name: GetReplicaOwner :one
SELECT u.state, u.domain_id, u.resource_policy_id
FROM users u
WHERE u.id = @id;

-- name: GetReplicaProject :one
SELECT p.state, p.domain_id, p.resource_policy_id
FROM projects p
WHERE p.id = @id;

-- name: GetReplicaDomain :one
SELECT d.resource_policy_id
FROM domains d
WHERE d.id = @id;

-- name: IsReplicaGroupUsable :one
SELECT EXISTS (SELECT 1 FROM project_resource_group_relations prr WHERE prr.project_id = @project_id AND prr.resource_group_id = @resource_group_id)
   AND EXISTS (SELECT 1 FROM domain_resource_group_relations drr WHERE drr.domain_id = @domain_id AND drr.resource_group_id = @resource_group_id)
   AND EXISTS (SELECT 1 FROM entity_memberships em
               JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project' AND pn.entity_id = @project_id
               JOIN virtual_entities un ON un.id = em.member_entity_id AND un.entity_type = 'user' AND un.entity_id = @user_id)
   AND EXISTS (SELECT 1 FROM resource_groups rg WHERE rg.id = @resource_group_id AND rg.is_active) AS usable;

-- name: GetReplicaPolicy :one
SELECT id, has_pending_resource_limit, max_containers_per_session, max_pending_session_count, max_tier,
    allow_sudo, container_uid_min, container_uid_max
FROM resource_policies
WHERE id = @id;

-- name: ListReplicaPendingLimits :many
SELECT t.slot_name, p.quantity::text AS quantity
FROM resource_policy_slots p
JOIN resource_slot_types t ON t.id = p.resource_slot_type_id
WHERE p.resource_policy_id = @resource_policy_id AND p.limit_type = 'pending' AND p.quantity IS NOT NULL;

-- name: CountReplicaPending :one
SELECT count(*)::integer
FROM sessions s
JOIN projects p ON p.id = s.project_id
WHERE s.state = 'pending'
    AND (sqlc.narg(user_id)::uuid IS NULL OR s.user_id = sqlc.narg(user_id))
    AND (sqlc.narg(project_id)::uuid IS NULL OR s.project_id = sqlc.narg(project_id))
    AND (sqlc.narg(domain_id)::uuid IS NULL OR p.domain_id = sqlc.narg(domain_id))
    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id));

-- name: ListReplicaPendingSlots :many
SELECT t.slot_name, sum(ra.requested)::text AS requested
FROM sessions s
JOIN projects p ON p.id = s.project_id
JOIN kernels k ON k.session_id = s.id AND k.is_current
JOIN resource_allocations ra ON ra.kernel_id = k.id
JOIN resource_slot_types t ON t.id = ra.resource_slot_type_id
WHERE s.state = 'pending'
    AND (sqlc.narg(user_id)::uuid IS NULL OR s.user_id = sqlc.narg(user_id))
    AND (sqlc.narg(project_id)::uuid IS NULL OR s.project_id = sqlc.narg(project_id))
    AND (sqlc.narg(domain_id)::uuid IS NULL OR p.domain_id = sqlc.narg(domain_id))
    AND (sqlc.narg(resource_group_id)::uuid IS NULL OR s.resource_group_id = sqlc.narg(resource_group_id))
GROUP BY t.slot_name;

-- name: LockReplicaOwners :exec
SELECT pg_advisory_xact_lock(hashtextextended('session_create:' || x.id::text, 0))
FROM (SELECT DISTINCT unnest(@owner_ids::uuid[]) AS id ORDER BY 1) AS x;

-- name: RecordUserDirectories :many
-- The user directories of the user in the `.local` vfolders of projects the session mounts: a missing one is made creating, whatever the state of the vfolder. It returns the rows it made.
INSERT INTO vfolder_user_directories (vfolder_id, user_id, state)
SELECT DISTINCT v.id, @user_id::uuid, 'creating'
FROM kernel_groups g
JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
JOIN vfolders v ON v.id = m.vfolder_id AND v.name = '.local'
JOIN projects p ON p.id = v.project_id AND p.type <> 'personal'
WHERE g.session_id = @session_id
ON CONFLICT (vfolder_id, user_id) DO NOTHING
RETURNING id;

-- name: ResetUserDirectories :many
-- The failed user directories of the user in the `.local` vfolders of projects the session mounts, except one whose code is in final_codes, are set back to creating. The rows are locked in id order first. It returns the rows it reset.
WITH targets AS (
    SELECT d.id
    FROM vfolder_user_directories d
    WHERE d.user_id = @user_id::uuid AND d.state = 'failed' AND COALESCE(d.failure_code, '') <> ALL(@final_codes::text[])
        AND d.vfolder_id IN (
            SELECT v.id
            FROM kernel_groups g
            JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = g.id
            JOIN vfolders v ON v.id = m.vfolder_id AND v.name = '.local'
            JOIN projects p ON p.id = v.project_id AND p.type <> 'personal'
            WHERE g.session_id = @session_id)
    ORDER BY d.id
    FOR UPDATE OF d
)
UPDATE vfolder_user_directories d
SET state = 'creating', failure_code = NULL, updated_at = now()
FROM targets t
WHERE d.id = t.id AND d.state = 'failed'
RETURNING d.id;

-- name: RemakeUserDirectories :many
-- The ready user directories of the users of the sessions that a current kernel of theirs refused to start with: its wait_reason begins, after an optional reason word, with marker. They are found by the user of the session and the mounts of the kernel, not by the message, and set back to creating, locked in id order.
WITH targets AS (
    SELECT d.id
    FROM vfolder_user_directories d
    WHERE d.state = 'ready'
        AND EXISTS (
            SELECT 1
            FROM sessions s
            JOIN kernels k ON k.session_id = s.id AND k.is_current AND k.state = 'terminated'
            JOIN runtime_objects o ON o.target_type = 'kernel' AND o.target_id = k.id
                AND o.observed->>'wait_reason' ~ ('^([A-Za-z]+: )?' || @marker::text)
            JOIN kernel_group_vfolder_mounts m ON m.kernel_group_id = k.kernel_group_id
            JOIN vfolders v ON v.id = m.vfolder_id AND v.name = '.local'
            JOIN projects p ON p.id = v.project_id AND p.type <> 'personal'
            WHERE s.id = ANY(@session_ids::uuid[]) AND d.user_id = s.user_id AND d.vfolder_id = v.id)
    ORDER BY d.id
    FOR UPDATE OF d
)
UPDATE vfolder_user_directories d
SET state = 'creating', updated_at = now()
FROM targets t
WHERE d.id = t.id AND d.state = 'ready'
RETURNING d.id;

-- name: EndUserDirectoryAttempts :exec
-- The attempt that made a remade user directory is over, so that the next request is a new attempt: the state of the old one is not the result.
UPDATE storage_proxy_attempts a
SET dead = true, unconfirmed = false, updated_at = now()
FROM runtime_objects o, vfolder_user_directories d
WHERE d.id = ANY(@ids::uuid[]) AND a.runtime_object_id = o.id
    AND o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text;

-- name: ForgetUserDirectoryOperations :exec
-- The report of the earlier operation of a reset user directory is not the report of the next one: the observation is cleared.
UPDATE runtime_objects o
SET observed_state = NULL, observed_at = NULL, observed = '{}'
FROM vfolder_user_directories d
WHERE d.id = ANY(@ids::uuid[])
    AND o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text;

-- name: GetReplicaResourceGroup :one
SELECT rg.is_active, rg.use_host_network, rg.network_driver, rg.allowed_session_types,
    sp.default_tier, sp.default_priority, sp.default_is_preemptible, sp.handler_options, sp.cuda_share_unit_memory
FROM resource_groups rg
LEFT JOIN scheduling_profiles sp ON sp.id = rg.scheduling_profile_id
WHERE rg.id = @id;

-- name: ListSlotTypeNames :many
SELECT id, slot_name
FROM resource_slot_types
WHERE id = ANY(@ids::uuid[]);

-- name: ListEnabledSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]) AND enabled;

-- name: ListRequiredSlotTypes :many
SELECT id, slot_name
FROM resource_slot_types
WHERE required AND enabled
ORDER BY rank;

-- name: GetReplicaImage :one
-- service_ports is the label an administrator set, or else the scanned one.
SELECT id, name, architecture, state, entrypoint, cmd,
    COALESCE(CASE WHEN label_overrides ? @label::text THEN label_overrides ->> @label::text ELSE labels ->> @label::text END, '')::text AS service_ports
FROM images
WHERE id = @id;

-- name: ListLiveVFolders :many
SELECT id, name
FROM vfolders
WHERE id = ANY(@ids::uuid[]) AND state NOT IN ('deleted', 'purging');

-- name: CountResourceGroupAgents :one
SELECT count(*)::integer
FROM agents
WHERE id = ANY(@ids::uuid[]) AND resource_group_id = @resource_group_id;

-- name: CreateReplicaSession :one
INSERT INTO sessions (
    name, session_type, tier, is_preemptible, priority, cluster_mode, cluster_size,
    session_group_id, resource_group_id, project_id, user_id, callback_url, state,
    network_type, network_id, agent_selection_policy, handler_options, interpolation, use_sudo,
    replica_id, desired_state, state_changed_at, updated_at
)
VALUES (
    @name, 'inference', @tier, @is_preemptible, @priority, @cluster_mode, @cluster_size,
    sqlc.narg(session_group_id), @resource_group_id, @project_id, @user_id, sqlc.narg(callback_url), 'pending',
    @network_type, sqlc.narg(network_id), @agent_selection_policy, @handler_options::jsonb, sqlc.narg(interpolation)::jsonb, @use_sudo,
    @replica_id, 'running', now(), now()
)
RETURNING id;

-- name: CreateKernelGroup :one
INSERT INTO kernel_groups (session_id, role, replica_count, image_id, image_name, architecture, shmem, startup_command, bootstrap_script, preopen_ports, cuda_devices, device_model_id,
    runs_image_command, image_command)
VALUES (@session_id, @role, @replica_count, sqlc.narg(image_id), sqlc.narg(image_name), sqlc.narg(architecture), sqlc.narg(shmem),
    sqlc.narg(startup_command), sqlc.narg(bootstrap_script), @preopen_ports::integer[], @cuda_devices, sqlc.narg(device_model_id),
    @runs_image_command, sqlc.narg(image_command)::text[])
RETURNING id;

-- name: CreateKernelGroupEnviron :exec
INSERT INTO kernel_group_environ (kernel_group_id, key, value)
SELECT @kernel_group_id, (@keys::varchar[])[i], (@values::text[])[i]
FROM generate_series(1, cardinality(@keys::varchar[])) AS i;

-- name: CreateKernelGroupResourceSlots :exec
INSERT INTO kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity)
SELECT @kernel_group_id, (@slot_type_ids::uuid[])[i], (@quantities::numeric[])[i]
FROM generate_series(1, cardinality(@slot_type_ids::uuid[])) AS i;

-- name: CreateKernelGroupVFolderMounts :exec
INSERT INTO kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm)
SELECT @kernel_group_id, (@vfolder_ids::uuid[])[i], (@subpaths::text[])[i], (@destinations::text[])[i], (@permissions::varchar[])[i]
FROM generate_series(1, cardinality(@vfolder_ids::uuid[])) AS i;

-- name: CreateKernel :one
INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, uid, main_gid, supplementary_gids, state, state_changed_at, updated_at)
VALUES (@session_id, @kernel_group_id, @cluster_idx, @local_rank, @cluster_hostname, sqlc.narg(uid), sqlc.narg(main_gid), @supplementary_gids::integer[], 'pending', now(), now())
RETURNING id;

-- name: CreateResourceAllocations :exec
INSERT INTO resource_allocations (kernel_id, resource_slot_type_id, requested)
SELECT @kernel_id::uuid, (@slot_type_ids::uuid[])[i], (@quantities::numeric[])[i]
FROM generate_series(1, cardinality(@slot_type_ids::uuid[])) AS i;

-- name: CreateSessionAgentRelations :exec
INSERT INTO session_agent_relations (session_id, agent_id)
SELECT @session_id, a FROM unnest(@agent_ids::uuid[]) AS x(a);

-- name: InsertSessionNetwork :one
-- The network a volatile session of more than one kernel owns, in the state creating.
INSERT INTO networks (name, driver, project_id, state, state_changed_at)
VALUES (@name, @driver, @project_id, 'creating', now())
RETURNING id;

-- name: SetNetworkOwner :exec
UPDATE networks SET owner_session_id = @session_id WHERE id = @id;

-- name: LockSessionsToTerminate :many
SELECT s.id, s.state, s.desired_state
FROM sessions s
WHERE s.id = ANY(@ids::uuid[]) AND s.state NOT IN ('terminated', 'cancelled')
ORDER BY s.id
FOR UPDATE;

-- name: RequestTerminateSessions :exec
UPDATE sessions
SET desired_state = 'terminated',
    force_requested_at = CASE WHEN @force::boolean THEN COALESCE(force_requested_at, now()) ELSE force_requested_at END,
    updated_at = now()
WHERE id = ANY(@ids::uuid[]);

-- name: ComponentEnviron :many
-- What each deployment that is a component of a deployment group gets for the components it
-- depends on. ingress_id is that of the access token; a dependency with no token gives no row.
SELECT c.deployment_id, t.deployment_id AS target_deployment_id, a.ingress_id, t.name, e.id AS dependency_id, e.token::text AS token
FROM deployment_group_components c
JOIN deployment_group_dependencies e ON e.component_id = c.id
JOIN deployment_group_components t ON t.id = e.depends_on_component_id
JOIN ingress_access_tokens a ON a.id = e.access_token_id
WHERE c.deployment_id = ANY(@deployment_ids::uuid[]) AND e.token IS NOT NULL;

-- name: SessionDeployments :many
-- The deployments the sessions of ids are replicas of.
SELECT r.deployment_id
FROM sessions s
JOIN replicas r ON r.id = s.replica_id
WHERE s.id = ANY(@session_ids::uuid[]);

-- name: RecordKernelDevices :many
-- Records the reported devices of each kernel: all of them or none, so nothing is written while
-- the agent of the kernel lacks one. A kernel that has a record of a device of that agent keeps
-- it, a replaced device included; a record of another agent is replaced. It returns the kernels
-- it recorded.
WITH reported AS (
    SELECT k.id AS kernel_id, COALESCE((e.value->>'agent_id')::uuid, k.agent_id) AS agent_id, e.value->>'driver' AS driver,
        e.value->>'pool' AS pool, e.value->>'device_name' AS device_name, (e.value->>'memory')::numeric AS memory
    FROM jsonb_array_elements(@devices::jsonb) AS e
    JOIN kernels k ON k.id = (e.value->>'kernel_id')::uuid
),
found AS (
    SELECT r.kernel_id, r.agent_id, d.id AS agent_device_id, COALESCE(r.memory, d.memory) AS memory
    FROM reported r
    LEFT JOIN agent_devices d ON d.agent_id = r.agent_id AND d.driver = r.driver AND d.pool = r.pool
        AND d.device_name = r.device_name AND d.gone_at IS NULL
),
writable AS (
    SELECT f.kernel_id
    FROM found f
    GROUP BY f.kernel_id, f.agent_id
    HAVING bool_and(f.agent_device_id IS NOT NULL)
        AND NOT EXISTS (
            SELECT 1 FROM kernel_devices kd JOIN agent_devices d ON d.id = kd.agent_device_id
            WHERE kd.kernel_id = f.kernel_id AND d.agent_id = f.agent_id
        )
),
replaced AS (
    DELETE FROM kernel_devices kd USING writable w WHERE kd.kernel_id = w.kernel_id
),
recorded AS (
    INSERT INTO kernel_devices (kernel_id, agent_device_id, memory)
    SELECT f.kernel_id, f.agent_device_id, f.memory
    FROM found f
    JOIN writable w ON w.kernel_id = f.kernel_id
    ON CONFLICT (kernel_id, agent_device_id) DO NOTHING
    RETURNING kernel_id
)
SELECT DISTINCT kernel_id::uuid AS kernel_id FROM recorded;

-- name: LockKernelDeviceModels :many
-- Locks the device models of the devices of the kernels in the order of their ids, as a merge
-- locks its two, before FillKernelDeviceModels refers to them.
SELECT id::uuid AS id FROM device_models
WHERE id IN (
    SELECT d.device_model_id
    FROM kernel_devices kd
    JOIN agent_devices d ON d.id = kd.agent_device_id
    WHERE kd.kernel_id = ANY(@kernel_ids::uuid[])
)
ORDER BY id
FOR KEY SHARE;

-- name: FillKernelDeviceModels :exec
-- Sets the device model and device memory of the kernels from their devices. Devices of several
-- models or memories leave both empty; devices with no model give the memory only. A value an
-- ended kernel has stays. A device model that is not locked, which a merge put on a device after
-- the lock, leaves both empty for the node report to fill.
WITH got AS (
    SELECT kd.kernel_id,
        count(DISTINCT d.memory) = 1 AND count(DISTINCT d.device_model_id) <= 1
            AND count(d.device_model_id) IN (0, count(*))
            AND bool_and(d.device_model_id IS NULL OR d.device_model_id = ANY(@model_ids::uuid[])) AS one_kind,
        (array_agg(d.device_model_id))[1]::uuid AS device_model_id, min(d.memory)::numeric AS memory
    FROM kernel_devices kd
    JOIN agent_devices d ON d.id = kd.agent_device_id
    WHERE kd.kernel_id = ANY(@kernel_ids::uuid[])
    GROUP BY kd.kernel_id
),
filled AS (
    SELECT kernel_id, CASE WHEN one_kind THEN device_model_id END AS device_model_id,
        CASE WHEN one_kind THEN memory END AS memory
    FROM got
)
UPDATE kernels k
SET device_model_id = f.device_model_id, device_memory = f.memory, updated_at = now()
FROM filled f
WHERE k.id = f.kernel_id
    AND (k.state NOT IN ('terminated', 'cancelled') OR (k.device_model_id IS NULL AND k.device_memory IS NULL))
    AND (k.device_model_id, k.device_memory) IS DISTINCT FROM (f.device_model_id, f.memory);

-- name: CreateSessionApps :exec
INSERT INTO session_apps (session_id, name, protocol, port)
SELECT @session_id, (@names::text[])[i], (@protocols::text[])[i], (@ports::integer[])[i]
FROM generate_series(1, cardinality(@names::text[])) AS i;

-- name: AddressCandidates :many
-- The sessions of the state whose main kernel runs, with a pending ingress frontend to write, by
-- the rule of the deployments: one not tried since it became pending, one whose cluster could not
-- be asked (the backoff decides) or one last tried the recheck time ago. The frontends of TCP apps
-- are not written. One not tried comes first, then the one tried longest ago.
SELECT s.id
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id AND b.entity_type = 'session'
JOIN sessions s ON s.id = b.entity_id
WHERE f.state = 'pending' AND s.state = @from_state::text AND NOT (s.id = ANY(@skip::uuid[]))
    AND (f.failure_reason IS NULL OR f.failure_reason = @unreached_reason::text
        OR f.updated_at <= now() - make_interval(secs => @recheck_secs::float8))
    AND NOT EXISTS (SELECT 1 FROM session_apps a WHERE a.session_id = s.id AND a.name = b.app_name AND a.protocol = 'tcp')
    -- The main kernel of AddressMainKernel, the one a write sends to.
    AND (SELECT k.state FROM kernels k JOIN kernel_groups g ON g.id = k.kernel_group_id AND g.role = 'main'
        WHERE k.session_id = s.id AND k.is_current ORDER BY k.local_rank LIMIT 1) = 'running'
    AND NOT EXISTS (
        SELECT 1
        FROM (
            SELECT h.from_state, h.to_state, h.result, h.attempts, h.updated_at
            FROM transition_history h
            WHERE h.target_id = s.id AND h.target_type = 'session' AND h.category = 'state'
                AND (h.from_state IS DISTINCT FROM h.to_state OR COALESCE(h.phase, '') = @phase)
            ORDER BY h.created_at DESC, h.id DESC
            LIMIT 1
        ) l
        WHERE l.result = 'failure' AND l.from_state = s.state AND l.to_state = s.state
            AND l.updated_at + LEAST(sqlc.arg(base_seconds)::float8 * power(2, LEAST(l.attempts - 1, @max_exponent::int)), sqlc.arg(max_seconds)::float8) * interval '1 second' > now()
    )
GROUP BY s.id
ORDER BY bool_or(f.failure_reason IS NULL) DESC, min(f.updated_at), s.id
LIMIT @lim;

-- name: PendingAddressFrontends :many
-- The pending frontends of the session that are due, by the rule of AddressCandidates.
SELECT f.id
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
WHERE b.entity_type = 'session' AND b.entity_id = @session_id::uuid AND f.state = 'pending'
    AND (f.failure_reason IS NULL OR f.failure_reason = @unreached_reason::text
        OR f.updated_at <= now() - make_interval(secs => @recheck_secs::float8))
    AND NOT EXISTS (SELECT 1 FROM session_apps a WHERE a.session_id = b.entity_id AND a.name = b.app_name AND a.protocol = 'tcp')
ORDER BY f.id;

-- name: LockAddressSession :many
-- Conflicts with the share lock of a write of a frontend of the session and with the lock of its
-- end, so that each waits for the other.
SELECT s.state
FROM sessions s
WHERE s.id = @id
FOR NO KEY UPDATE;

-- name: AddressMainKernel :many
-- The running main kernel of the session, the one of the lowest rank of its main group.
SELECT k.id, (k.state = 'running')::boolean AS running
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id AND g.role = 'main'
WHERE k.session_id = @session_id::uuid AND k.is_current
ORDER BY k.local_rank
LIMIT 1;

-- name: AddressBackends :many
-- Every backend of the session with the port of its app. A backend whose app the session does not
-- have is left out: it has no port.
SELECT b.id, a.port
FROM ingress_backends b
JOIN session_apps a ON a.session_id = b.entity_id AND a.name = b.app_name
WHERE b.entity_type = 'session' AND b.entity_id = @session_id::uuid
ORDER BY b.id;

-- name: HasUntriedAddresses :one
-- Whether a session of the state with a running main kernel, the one of AddressMainKernel, has a
-- frontend not tried since it became pending.
SELECT EXISTS (
    SELECT 1
    FROM ingress_frontends f
    JOIN ingress_backends b ON b.ingress_id = f.ingress_id AND b.entity_type = 'session'
    JOIN sessions s ON s.id = b.entity_id
    WHERE f.state = 'pending' AND f.failure_reason IS NULL AND s.state = @from_state::text
        AND NOT EXISTS (SELECT 1 FROM session_apps a WHERE a.session_id = s.id AND a.name = b.app_name AND a.protocol = 'tcp')
        AND (SELECT k.state FROM kernels k JOIN kernel_groups g ON g.id = k.kernel_group_id AND g.role = 'main'
            WHERE k.session_id = s.id AND k.is_current ORDER BY k.local_rank LIMIT 1) = 'running'
);

-- name: GetReplicaImageSource :one
-- The registry of the image and its runtime path: the label an administrator set, or else the
-- scanned one.
SELECT COALESCE(n.registry_id, '00000000-0000-0000-0000-000000000000')::uuid AS registry_id,
    COALESCE(CASE WHEN i.label_overrides ? 'ai.backend.runtime-path' THEN i.label_overrides->>'ai.backend.runtime-path'
        ELSE i.labels->>'ai.backend.runtime-path' END, '')::text AS runtime_path
FROM images i
LEFT JOIN container_registry_namespaces n ON n.id = i.namespace_id
WHERE i.id = @id;

-- name: ListReplicaMountPlaces :many
-- Where the vfolders are. user_directory is as in KernelGroupMounts.
SELECT v.id, v.storage_volume_id, v.relative_path,
    (v.name = '.local' AND COALESCE(p.type, 'personal') <> 'personal')::bool AS user_directory
FROM vfolders v
LEFT JOIN projects p ON p.id = v.project_id
WHERE v.id = ANY(@ids::uuid[]);

-- name: GetReplicaRevisionServing :one
SELECT r.termination_grace_period,
    ARRAY(SELECT p.port FROM deployment_revision_ports p WHERE p.deployment_revision_id = r.id
        ORDER BY p.position)::integer[] AS ports,
    r.health_check_port, r.health_check_path, r.health_check_interval, r.health_check_max_retries,
    r.health_check_initial_delay, r.health_check_max_wait_time, r.health_check_expected_status_code
FROM deployment_revisions r
WHERE r.id = @id;

-- name: ListReplicaDeviceModelNames :many
SELECT driver, model_name
FROM device_model_names
WHERE device_model_id = @device_model_id
ORDER BY driver, model_name;

-- name: GetReplicaDeviceMemory :one
-- The memory of the smallest GPU of the agents of the resource group, of the device model when
-- one is asked for; 0 when there is none.
SELECT COALESCE(min(d.memory), 0)::bigint AS memory
FROM agent_devices d
JOIN agents a ON a.id = d.agent_id
WHERE a.resource_group_id = @resource_group_id AND d.gone_at IS NULL
    AND (sqlc.narg(device_model_id)::uuid IS NULL OR d.device_model_id = sqlc.narg(device_model_id)::uuid);

-- name: ListReplicaDependencies :many
-- The names of the components the deployment depends on, empty for one that is gone.
SELECT COALESCE(t.name, '')::text AS name
FROM deployment_group_components c
JOIN deployment_group_dependencies d ON d.component_id = c.id
LEFT JOIN deployment_group_components t ON t.id = d.depends_on_component_id
WHERE c.deployment_id = @deployment_id
ORDER BY 1;

-- name: RecordRevisionUserDirectories :many
-- As RecordUserDirectories, for the `.local` vfolders of projects a revision mounts. It returns the rows it made.
INSERT INTO vfolder_user_directories (vfolder_id, user_id, state)
SELECT DISTINCT x.id, @user_id::uuid, 'creating'
FROM unnest(@vfolder_ids::uuid[]) AS x(id)
ON CONFLICT (vfolder_id, user_id) DO NOTHING
RETURNING id;

-- name: ListRevisionUserDirectories :many
-- The user directories of the user in the vfolders, with the reason of a failed one as UserDirectoryFailedReasons.
SELECT d.vfolder_id, d.state, COALESCE(o.observed->>'code', d.failure_code, '')::text AS error_code, COALESCE(o.observed->>'message', '')::text AS message
FROM vfolder_user_directories d
LEFT JOIN runtime_objects o ON o.external_kind = 'storage_operation' AND o.external_id = 'create_user_directory:' || d.vfolder_id::text || ':' || d.user_id::text
WHERE d.user_id = @user_id::uuid AND d.vfolder_id = ANY(@vfolder_ids::uuid[])
ORDER BY d.vfolder_id;

-- name: ResetRevisionUserDirectories :many
-- As ResetUserDirectories, for the vfolders a revision mounts.
WITH targets AS (
    SELECT d.id
    FROM vfolder_user_directories d
    WHERE d.user_id = @user_id::uuid AND d.state = 'failed' AND COALESCE(d.failure_code, '') <> ALL(@final_codes::text[])
        AND d.vfolder_id = ANY(@vfolder_ids::uuid[])
    ORDER BY d.id
    FOR UPDATE OF d
)
UPDATE vfolder_user_directories d
SET state = 'creating', failure_code = NULL, updated_at = now()
FROM targets t
WHERE d.id = t.id AND d.state = 'failed'
RETURNING d.id;

-- name: SessionReplicaGroup :many
-- The replica group of the replica of a session, no row for a session of none.
SELECT r.replica_group_id
FROM sessions s
JOIN replicas r ON r.id = s.replica_id
WHERE s.id = @id;
