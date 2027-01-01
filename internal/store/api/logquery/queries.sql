-- name: LogSessionTimes :many
SELECT created_at, terminated_at FROM sessions WHERE id = @session_id;

-- The main kernel of every generation of a session: the lowest local_rank of the main group,
-- which a restart keeps. local_rank numbers the kernels of the whole session.
-- name: LogMainKernels :many
SELECT k.id
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.session_id = @session_id AND g.role = 'main'
  AND k.local_rank = (SELECT min(m.local_rank) FROM kernels m WHERE m.session_id = k.session_id AND m.kernel_group_id = k.kernel_group_id)
ORDER BY k.id;

-- name: LogSources :many
SELECT id FROM data_sources WHERE signal = 'log' ORDER BY id;
