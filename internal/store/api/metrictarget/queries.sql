-- A terminated agent keeps its address, which a new agent of the host may have.
-- The data source of an agent is its linked one, else the default one: the nil id with none.
-- name: ListMetricTargetAgents :many
SELECT a.id, a.resource_group_id, COALESCE(a.addr, '')::text AS addr,
  COALESCE(d.id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id,
  COALESCE(d.name, '')::text AS data_source_name
FROM agents a
LEFT JOIN execution_environments e ON e.id = a.execution_environment_id
LEFT JOIN agent_data_sources l ON l.agent_id = a.id AND l.signal = 'metric'
LEFT JOIN data_sources d ON d.id = COALESCE(l.data_source_id, (SELECT id FROM data_sources WHERE signal = 'metric' AND is_default))
WHERE e.kind IS DISTINCT FROM 'kubernetes'
  AND NOT EXISTS (SELECT 1 FROM runtime_objects o
    WHERE o.target_type = 'agent' AND o.target_id = a.id AND o.observed_state = 'terminated')
ORDER BY a.id;

-- The state NOT IN condition is that of the partial index ix_kernels_unfinished.
-- name: ListMetricTargetKernels :many
SELECT k.id AS kernel_id, k.session_id, a.id AS agent_id, COALESCE(a.addr, '')::text AS addr,
  s.resource_group_id, s.project_id, p.domain_id, s.user_id,
  COALESCE(r.deployment_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS deployment_id,
  COALESCE(d.id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS data_source_id,
  COALESCE(d.name, '')::text AS data_source_name
FROM kernels k
JOIN agents a ON a.id = k.agent_id
JOIN sessions s ON s.id = k.session_id
JOIN projects p ON p.id = s.project_id
LEFT JOIN replicas r ON r.id = s.replica_id
LEFT JOIN execution_environments e ON e.id = a.execution_environment_id
LEFT JOIN agent_data_sources l ON l.agent_id = a.id AND l.signal = 'metric'
LEFT JOIN data_sources d ON d.id = COALESCE(l.data_source_id, (SELECT id FROM data_sources WHERE signal = 'metric' AND is_default))
WHERE k.state = 'running' AND k.state NOT IN ('terminated', 'cancelled') AND k.is_current
  AND e.kind IS DISTINCT FROM 'kubernetes'
ORDER BY k.id;
