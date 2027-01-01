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

-- The size of what LogStoredOutputs reads with the same arguments.
-- name: LogStoredSize :one
SELECT count(*) AS kernels, COALESCE(sum(octet_length(container_log)), 0)::bigint AS bytes
FROM kernels
WHERE session_id = @session_id AND id = ANY(@kernel_ids::uuid[]) AND container_log IS NOT NULL;

-- The stored output of the kernels of one session among kernel_ids. A kernel of another session
-- is not read.
-- name: LogStoredOutputs :many
SELECT id, container_log
FROM kernels
WHERE session_id = @session_id AND id = ANY(@kernel_ids::uuid[]) AND container_log IS NOT NULL
ORDER BY created_at, local_rank, id;

-- name: LogSources :many
SELECT id FROM data_sources WHERE signal = 'log' ORDER BY id;
