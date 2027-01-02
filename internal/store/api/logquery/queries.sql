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

-- What tells the lines of the replicas of replica_ids: the session of one that runs as a session
-- (the nil UUID for none), the runtime_id of one that runs without.
-- name: LogReplicaTargets :many
SELECT COALESCE(s.id, '00000000-0000-0000-0000-000000000000')::uuid AS session_id, r.runtime_id
FROM replicas r
LEFT JOIN sessions s ON s.replica_id = r.id
WHERE r.id = ANY(@replica_ids::uuid[])
ORDER BY r.id;

-- The replicas recorded by the pairs of group_ids and runtime_ids, and those of the sessions of
-- session_ids. The two ANY conditions read the unique index of the pair, which the IN matches.
-- name: LogLineReplicas :many
SELECT r.id, NULL::uuid AS session_id, r.replica_group_id, r.runtime_id, r.deployment_id
FROM replicas r
WHERE r.replica_group_id = ANY(@group_ids::uuid[]) AND r.runtime_id = ANY(@runtime_ids::text[])
  AND (r.replica_group_id, r.runtime_id) IN (SELECT unnest(@group_ids::uuid[]), unnest(@runtime_ids::text[]))
UNION ALL
SELECT r.id, s.id, r.replica_group_id, r.runtime_id, r.deployment_id
FROM sessions s
JOIN replicas r ON r.id = s.replica_id
WHERE s.id = ANY(@session_ids::uuid[]);
