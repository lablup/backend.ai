-- name: ListEnabledPolicies :many
-- retention_policies has no index on enabled: delete the mark when it has one.
/* @sqlc-vet-disable */
SELECT p.id, p.category, (EXTRACT(EPOCH FROM p.retention_period)::bigint / 86400)::int AS retention_days, p.last_swept_at
FROM retention_policies p
WHERE p.enabled
ORDER BY p.last_swept_at ASC NULLS FIRST, p.id;

-- name: MarkSwept :exec
-- updated_at is the time of the last edit of the policy, so the sweep does not move it.
UPDATE retention_policies
SET last_swept_at = now()
WHERE id = @id;

-- name: DeleteAuditLogs :execrows
DELETE FROM audit_logs
WHERE id IN (SELECT a.id FROM audit_logs a WHERE a.created_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id) ORDER BY a.created_at, a.id LIMIT @lim);

-- name: DeleteErrorLogs :execrows
DELETE FROM error_logs
WHERE id IN (SELECT e.id FROM error_logs e WHERE e.created_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id) ORDER BY e.created_at, e.id LIMIT @lim);

-- name: DeleteLoginHistory :execrows
DELETE FROM login_history
WHERE id IN (SELECT l.id FROM login_history l WHERE l.created_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id) ORDER BY l.created_at, l.id LIMIT @lim);

-- name: DeleteLoginSessions :execrows
-- Only a session that was invalidated has invalidated_at.
DELETE FROM login_sessions
WHERE id IN (SELECT l.id FROM login_sessions l WHERE l.invalidated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id) ORDER BY l.invalidated_at, l.id LIMIT @lim);

-- name: DeleteKernelUsageRecords :execrows
DELETE FROM kernel_usage_records
WHERE id IN (SELECT k.id FROM kernel_usage_records k WHERE k.period_end < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id) ORDER BY k.period_end, k.id LIMIT @lim);

-- name: DeleteSessionAppRequests :execrows
-- The statuses are those of session.AppRequestStatus.Finished, which change updated_at last.
DELETE FROM session_app_requests
WHERE id IN (SELECT r.id FROM session_app_requests r WHERE r.status IN ('succeeded', 'failed', 'superseded') AND r.updated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id) ORDER BY r.updated_at, r.id LIMIT @lim);

-- name: LockFinishedSessions :many
-- A finished session is terminated or cancelled; its terminated_at is set. One that a pending or
-- stopped session depends on is kept: the dependency goes with the row, and the waiting session
-- would start.
SELECT s.id
FROM sessions s
WHERE s.state IN ('terminated', 'cancelled') AND s.terminated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id)
    -- A releasing frontend still has an address to close, and a registered Service is not deleted
    -- yet: the session is kept until neither is left.
    AND NOT EXISTS (SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'session' AND b.entity_id = s.id AND f.state = 'releasing')
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
    AND NOT EXISTS (SELECT 1 FROM session_dependencies d JOIN sessions w ON w.id = d.session_id
        WHERE d.depends_on = s.id AND w.state IN ('pending', 'stopped'))
ORDER BY s.terminated_at, s.id
LIMIT @lim
FOR UPDATE OF s SKIP LOCKED;

-- name: AwaitedSessions :many
-- The sessions of ids that a pending or stopped session depends on. Run after the lock of ids: it
-- sees a dependency committed after the snapshot of the lock, and the lock holds back a new one.
SELECT DISTINCT d.depends_on
FROM session_dependencies d
JOIN sessions w ON w.id = d.session_id
WHERE d.depends_on = ANY(@ids::uuid[]) AND w.state IN ('pending', 'stopped');

-- name: HasFinishedSessions :one
SELECT EXISTS (
    SELECT 1 FROM sessions s
    WHERE s.state IN ('terminated', 'cancelled') AND s.terminated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id)
    -- A releasing frontend still has an address to close, and a registered Service is not deleted
    -- yet: the session is kept until neither is left.
    AND NOT EXISTS (SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'session' AND b.entity_id = s.id AND f.state = 'releasing')
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
    AND NOT EXISTS (SELECT 1 FROM session_dependencies d JOIN sessions w ON w.id = d.session_id
        WHERE d.depends_on = s.id AND w.state IN ('pending', 'stopped'))
)::boolean AS present;

-- name: CountKernelsOfSessions :many
SELECT k.session_id, count(*)::int AS kernel_count
FROM kernels k
WHERE k.session_id = ANY(@session_ids::uuid[])
GROUP BY k.session_id;

-- name: DeleteKernelsOfSessions :execrows
DELETE FROM kernels
WHERE session_id = ANY(@session_ids::uuid[]);

-- name: DeleteSessions :execrows
-- The kernel groups, the dependencies, the designated agents and the idle checks go with the row.
DELETE FROM sessions
WHERE id = ANY(@ids::uuid[]);

-- name: DeleteFinishedReplicas :execrows
-- The ended replicas that run without a session, kept as long as sessions. One with an
-- allocation that is not freed, or whose usage is not recorded up to its end within the lookback
-- of fair share, is kept.
DELETE FROM replicas
WHERE id IN (
    SELECT r.id
    FROM replicas r
    WHERE r.runtime_id IS NOT NULL AND r.state = 'terminated'
        AND r.terminated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id)
        AND NOT EXISTS (SELECT 1 FROM resource_allocations a WHERE a.replica_id = r.id AND a.freed_at IS NULL)
        AND NOT EXISTS (
            SELECT 1
            FROM deployments d
            JOIN resource_groups g ON g.id = d.resource_group_id
            JOIN scheduling_profiles sp ON sp.id = g.scheduling_profile_id
            WHERE d.id = r.deployment_id AND r.started_at IS NOT NULL
                AND r.terminated_at > COALESCE(r.last_observed_at, r.started_at)
                AND r.terminated_at >= now() - sp.fair_share_lookback_days * interval '1 day'
        )
    ORDER BY r.terminated_at, r.id
    LIMIT @lim
);
