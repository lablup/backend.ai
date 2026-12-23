-- The data source each node of a session is linked to, the nil id for a node with none.
-- name: SessionNodeSources :many
SELECT DISTINCT COALESCE(l.data_source_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id
FROM kernels k
LEFT JOIN agent_data_sources l ON l.agent_id = k.agent_id AND l.signal = 'metric'
WHERE k.session_id = @session_id AND k.agent_id IS NOT NULL;

-- The nodes of the kernels that ran between since and until.
-- name: DeploymentNodeSources :many
SELECT DISTINCT COALESCE(l.data_source_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id
FROM replicas r
JOIN sessions s ON s.replica_id = r.id
JOIN kernels k ON k.session_id = s.id
LEFT JOIN agent_data_sources l ON l.agent_id = k.agent_id AND l.signal = 'metric'
WHERE r.deployment_id = @deployment_id AND k.agent_id IS NOT NULL
  AND k.created_at <= @until::timestamptz AND (k.terminated_at IS NULL OR k.terminated_at >= @since::timestamptz);

-- name: AgentSource :many
SELECT data_source_id FROM agent_data_sources WHERE agent_id = @agent_id AND signal = 'metric';

-- name: DefaultSource :many
SELECT id FROM data_sources WHERE signal = 'metric' AND is_default;

-- name: MetricSourceExists :one
SELECT EXISTS (SELECT 1 FROM data_sources WHERE id = @id AND signal = 'metric')::boolean;

-- The pages of the sessions of a scope that lived after since, newest first. A page starts below
-- (before_at, before_id). The unfinished sessions (no terminated_at, the stopped ones included)
-- and those that ended since are read apart, so each reads an index.
-- name: SessionsOfUser :many
SELECT c.id, c.created_at FROM (
  (SELECT id, created_at FROM sessions
   WHERE user_id = sqlc.arg(user_id)::uuid
     AND terminated_at IS NULL
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
  UNION ALL
  (SELECT id, created_at FROM sessions
   WHERE user_id = sqlc.arg(user_id)::uuid
     AND terminated_at >= @since::timestamptz
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
) AS c
ORDER BY c.created_at DESC, c.id DESC
LIMIT @page_size;

-- name: SessionsOfProject :many
SELECT c.id, c.created_at FROM (
  (SELECT id, created_at FROM sessions
   WHERE project_id = sqlc.arg(project_id)::uuid
     AND terminated_at IS NULL
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
  UNION ALL
  (SELECT id, created_at FROM sessions
   WHERE project_id = sqlc.arg(project_id)::uuid
     AND terminated_at >= @since::timestamptz
     AND (created_at, id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY created_at DESC, id DESC
   LIMIT @page_size)
) AS c
ORDER BY c.created_at DESC, c.id DESC
LIMIT @page_size;

-- name: SessionsOfDomain :many
SELECT c.id, c.created_at FROM (
  (SELECT s.id, s.created_at FROM sessions s JOIN projects p ON p.id = s.project_id
   WHERE p.domain_id = sqlc.arg(domain_id)::uuid
     AND s.terminated_at IS NULL
     AND (s.created_at, s.id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY s.created_at DESC, s.id DESC
   LIMIT @page_size)
  UNION ALL
  (SELECT s.id, s.created_at FROM sessions s JOIN projects p ON p.id = s.project_id
   WHERE p.domain_id = sqlc.arg(domain_id)::uuid
     AND s.terminated_at >= @since::timestamptz
     AND (s.created_at, s.id) < (@before_at::timestamptz, @before_id::uuid)
   ORDER BY s.created_at DESC, s.id DESC
   LIMIT @page_size)
) AS c
ORDER BY c.created_at DESC, c.id DESC
LIMIT @page_size;
