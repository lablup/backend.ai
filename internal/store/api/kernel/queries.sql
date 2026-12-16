-- name: ListKernelsByID :many
SELECT k.id, k.session_id, k.kernel_group_id, g.role, k.cluster_idx, k.local_rank, k.cluster_hostname, k.agent_id,
    k.is_current, k.state, k.state_changed_at, k.result, k.exit_code, k.started_at, k.terminated_at, k.created_at, k.updated_at
FROM kernels k
JOIN kernel_groups g ON g.id = k.kernel_group_id
WHERE k.id = ANY(@ids::uuid[]);
