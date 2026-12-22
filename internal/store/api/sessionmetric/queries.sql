-- The data source each node of a session is linked to, the nil id for a node with none.
-- name: SessionNodeSources :many
SELECT DISTINCT COALESCE(l.data_source_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id
FROM kernels k
LEFT JOIN agent_data_sources l ON l.agent_id = k.agent_id AND l.signal = 'metric'
WHERE k.session_id = @session_id AND k.agent_id IS NOT NULL;

-- name: DeploymentNodeSources :many
SELECT DISTINCT COALESCE(l.data_source_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id
FROM replicas r
JOIN sessions s ON s.replica_id = r.id
JOIN kernels k ON k.session_id = s.id
LEFT JOIN agent_data_sources l ON l.agent_id = k.agent_id AND l.signal = 'metric'
WHERE r.deployment_id = @deployment_id AND k.agent_id IS NOT NULL;

-- name: AgentSource :many
SELECT data_source_id FROM agent_data_sources WHERE agent_id = @agent_id AND signal = 'metric';

-- name: DefaultSource :many
SELECT id FROM data_sources WHERE signal = 'metric' AND is_default;

-- name: MetricSourceExists :one
SELECT EXISTS (SELECT 1 FROM data_sources WHERE id = @id AND signal = 'metric')::boolean;

-- name: GetSource :one
SELECT id, name, kind, config, secret FROM data_sources WHERE id = @id;

-- name: SessionsOfUser :many
SELECT id FROM sessions WHERE user_id = sqlc.arg(user_id)::uuid;

-- name: SessionsOfProject :many
SELECT id FROM sessions WHERE project_id = @project_id;

-- name: SessionsOfDomain :many
SELECT s.id FROM projects p JOIN sessions s ON s.project_id = p.id WHERE p.domain_id = sqlc.arg(domain_id)::uuid;
