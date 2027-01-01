-- The data source each node of a session is linked to, the nil id for a node with none.
-- name: SessionNodeSources :many
SELECT DISTINCT COALESCE(l.data_source_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id
FROM kernels k
LEFT JOIN agent_data_sources l ON l.agent_id = k.agent_id AND l.signal = 'metric'
WHERE k.session_id = @session_id AND k.agent_id IS NOT NULL;

-- The nodes of the replicas that ran between since and until: those of the kernels of a replica of
-- a session, and that of a replica without one.
-- name: DeploymentNodeSources :many
SELECT DISTINCT COALESCE(l.data_source_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id
FROM (
  SELECT k.agent_id
  FROM replicas r
  JOIN sessions s ON s.replica_id = r.id
  JOIN kernels k ON k.session_id = s.id
  WHERE r.deployment_id = @deployment_id AND k.agent_id IS NOT NULL
    AND k.created_at <= @until::timestamptz AND (k.terminated_at IS NULL OR k.terminated_at >= @since::timestamptz)
  UNION ALL
  SELECT r.agent_id
  FROM replicas r
  WHERE r.deployment_id = @deployment_id AND r.runtime_id IS NOT NULL AND r.agent_id IS NOT NULL
    AND r.created_at <= @until::timestamptz AND (r.terminated_at IS NULL OR r.terminated_at >= @since::timestamptz)
) AS n
LEFT JOIN agent_data_sources l ON l.agent_id = n.agent_id AND l.signal = 'metric';

-- name: AgentSource :many
SELECT data_source_id FROM agent_data_sources WHERE agent_id = @agent_id AND signal = 'metric';

-- name: DefaultSource :many
SELECT id FROM data_sources WHERE signal = 'metric' AND is_default;

-- name: MetricSourceExists :one
SELECT EXISTS (SELECT 1 FROM data_sources WHERE id = @id AND signal = 'metric')::boolean;
