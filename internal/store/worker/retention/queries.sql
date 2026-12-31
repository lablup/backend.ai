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
-- A finished session is terminated or cancelled; its terminated_at is set.
SELECT s.id
FROM sessions s
WHERE s.state IN ('terminated', 'cancelled') AND s.terminated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id)
    -- A releasing frontend still has an address to close, and a registered Service is not deleted
    -- yet: the session is kept until neither is left.
    AND NOT EXISTS (SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'session' AND b.entity_id = s.id AND f.state = 'releasing')
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
ORDER BY s.terminated_at, s.id
LIMIT @lim
FOR UPDATE OF s SKIP LOCKED;

-- name: HasFinishedSessions :one
SELECT EXISTS (
    SELECT 1 FROM sessions s
    WHERE s.state IN ('terminated', 'cancelled') AND s.terminated_at < now() - (SELECT p.retention_period FROM retention_policies p WHERE p.id = @policy_id)
    -- A releasing frontend still has an address to close, and a registered Service is not deleted
    -- yet: the session is kept until neither is left.
    AND NOT EXISTS (SELECT 1 FROM ingress_backends b JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'session' AND b.entity_id = s.id AND f.state = 'releasing')
    AND NOT EXISTS (SELECT 1 FROM runtime_objects o WHERE o.external_kind = 'session_app_service' AND o.external_id = s.id::text)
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
