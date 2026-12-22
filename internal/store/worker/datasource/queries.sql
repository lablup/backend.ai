-- name: InsertDefaultDataSource :execrows
INSERT INTO data_sources (name, signal, kind, config, secret, is_default)
VALUES (@name, @signal, @kind, @config, sqlc.narg(secret), true)
ON CONFLICT DO NOTHING;

-- name: GetDefaultDataSource :many
SELECT id, name, kind, config, secret FROM data_sources WHERE signal = @signal AND is_default;
