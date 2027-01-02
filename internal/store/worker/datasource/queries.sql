-- name: InsertDefaultDataSource :execrows
INSERT INTO data_sources (name, signal, kind, config, secret, is_default)
VALUES (@name, @signal, @kind, @config, sqlc.narg(secret), true)
ON CONFLICT DO NOTHING;

-- name: GetDefaultDataSource :many
SELECT id, name, kind, config, secret FROM data_sources WHERE signal = @signal AND is_default;

-- name: ListNodeDataSources :many
-- The data source of each node of the environment that has one, by the agent that stands for it,
-- named `<environment>_<node>`.
SELECT a.name AS agent_name, e.name AS environment_name, d.id, d.name, d.kind, d.config, d.secret
FROM agent_data_sources l
JOIN agents a ON a.id = l.agent_id
JOIN execution_environments e ON e.id = a.execution_environment_id
JOIN data_sources d ON d.id = l.data_source_id
WHERE l.signal = @signal AND e.id = @environment_id
ORDER BY a.name;
