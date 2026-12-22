-- name: InsertDefaultDataSource :execrows
INSERT INTO data_sources (name, signal, kind, config, secret, is_default)
VALUES (@name, @signal, @kind, @config, sqlc.narg(secret), true)
ON CONFLICT DO NOTHING;

-- name: GetDefaultDataSource :many
SELECT id, name, kind, config, secret FROM data_sources WHERE signal = @signal AND is_default;

-- name: GetDataSourceConnection :many
SELECT id, name, kind, config, secret FROM data_sources WHERE id = @id;

-- name: CreateDataSource :one
INSERT INTO data_sources (name, signal, kind, config, secret, is_default)
VALUES (@name, @signal, @kind, @config, sqlc.narg(secret), @is_default)
RETURNING id, name, signal, kind, config, (secret IS NOT NULL)::boolean AS has_secret, is_default, created_at, updated_at;

-- name: GetDataSource :one
SELECT id, name, signal, kind, config, (secret IS NOT NULL)::boolean AS has_secret, is_default, created_at, updated_at
FROM data_sources
WHERE id = @id;

-- name: GetDataSourceSignal :one
SELECT signal FROM data_sources WHERE id = @id;

-- name: LockDataSourcesOfSignal :many
SELECT id FROM data_sources WHERE signal = @signal ORDER BY id FOR NO KEY UPDATE;

-- The lock of an update: a link, which holds KEY SHARE for its foreign key check, runs with it.
-- name: LockDataSource :one
SELECT name, signal, kind, config, secret, is_default FROM data_sources WHERE id = @id FOR NO KEY UPDATE;

-- The lock of a purge: it waits for the links and they wait for it.
-- name: LockDataSourceForPurge :one
SELECT is_default FROM data_sources WHERE id = @id FOR UPDATE;

-- name: ShareDataSourceSignal :one
SELECT signal FROM data_sources WHERE id = @id FOR KEY SHARE;

-- name: LockDataSourceLinks :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: ClearDefaultDataSource :exec
UPDATE data_sources SET is_default = false, updated_at = now()
WHERE signal = @signal AND is_default AND id <> @id;

-- name: UpdateDataSource :one
UPDATE data_sources
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    config = COALESCE(sqlc.narg(config)::jsonb, config),
    secret = CASE WHEN @set_secret::boolean THEN sqlc.narg(secret)::text ELSE secret END,
    is_default = COALESCE(sqlc.narg(is_default)::boolean, is_default),
    updated_at = now()
WHERE id = @id
RETURNING id, name, signal, kind, config, (secret IS NOT NULL)::boolean AS has_secret, is_default, created_at, updated_at;

-- name: DataSourceNameTaken :one
SELECT EXISTS (SELECT 1 FROM data_sources WHERE name = @name AND id IS DISTINCT FROM sqlc.narg(id)::uuid)::boolean;

-- name: HasDefaultDataSource :one
SELECT EXISTS (SELECT 1 FROM data_sources WHERE signal = @signal AND is_default)::boolean;

-- name: DataSourceHasAgents :one
SELECT EXISTS (SELECT 1 FROM agent_data_sources WHERE data_source_id = @data_source_id)::boolean;

-- name: PurgeDataSource :execrows
DELETE FROM data_sources WHERE id = @id;

-- name: ShareDataSourceAgent :one
SELECT id FROM agents WHERE id = @id FOR KEY SHARE;

-- name: SetAgentDataSource :execrows
INSERT INTO agent_data_sources (agent_id, signal, data_source_id)
VALUES (@agent_id, @signal, @data_source_id)
ON CONFLICT (agent_id, signal) DO UPDATE SET data_source_id = EXCLUDED.data_source_id;

-- name: DeleteAgentDataSource :one
DELETE FROM agent_data_sources
WHERE agent_id = @agent_id AND data_source_id = @data_source_id
RETURNING signal;

-- name: ListDataSourceAgentTargets :many
SELECT DISTINCT agent_id FROM agent_data_sources WHERE data_source_id = ANY(@data_source_ids::uuid[]);

-- name: ListAgentDataSourceTargets :many
SELECT DISTINCT data_source_id FROM agent_data_sources WHERE agent_id = ANY(@agent_ids::uuid[]);

-- name: ListDataSourcesWithSecret :many
SELECT id FROM data_sources WHERE id = ANY(@ids::uuid[]) AND secret IS NOT NULL;
