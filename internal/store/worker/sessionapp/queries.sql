-- name: Claim :one
-- The oldest pending request whose kernel and app have no running one. The pending rows come from
-- ix_session_app_requests_pending and the running one of a kernel from the index of kernel_id.
UPDATE session_app_requests
SET status = 'running', updated_at = now()
WHERE id = (
        SELECT p.id
        FROM session_app_requests p
        WHERE p.status = 'pending'
            AND NOT EXISTS (
                SELECT 1 FROM session_app_requests o
                WHERE o.kernel_id = p.kernel_id AND o.app_name = p.app_name AND o.status = 'running'
            )
        ORDER BY p.created_at, p.id
        LIMIT 1
        FOR UPDATE OF p SKIP LOCKED
    )
    AND status = 'pending'
RETURNING id;

-- name: Running :many
SELECT id FROM session_app_requests WHERE status = 'running' ORDER BY created_at, id;

-- name: Get :one
SELECT r.id, r.session_id, r.kernel_id, r.app_name, r.operation, r.arguments, r.environ,
    EXTRACT(EPOCH FROM now() - r.updated_at)::float8 AS running_seconds,
    k.is_current, k.state AS kernel_state, s.state AS session_state, a.execution_environment_id
FROM session_app_requests r
JOIN kernels k ON k.id = r.kernel_id
JOIN sessions s ON s.id = r.session_id
LEFT JOIN agents a ON a.id = k.agent_id
WHERE r.id = @id AND r.status = 'running';

-- name: Finish :exec
UPDATE session_app_requests
SET status = @status, error_message = sqlc.narg(error_message), updated_at = now()
WHERE id = @id AND status = 'running';
