-- name: LogSessionTimes :many
SELECT started_at, terminated_at FROM sessions WHERE id = @session_id;

-- The main kernel of every generation of a session.
-- name: LogMainKernels :many
SELECT k.id
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.session_id = @session_id AND g.role = 'main' AND k.local_rank = 0
ORDER BY k.id;

-- name: LogSources :many
SELECT id FROM data_sources WHERE signal = 'log' ORDER BY id;
