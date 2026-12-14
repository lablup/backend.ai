-- name: ListEntityExtensionStates :many
SELECT kind, name, enabled
FROM entity_extensions
ORDER BY kind, name;

-- name: EnableEntityExtension :one
UPDATE entity_extensions
SET enabled = true, updated_at = now()
WHERE kind = @kind AND name = @name AND NOT enabled
RETURNING enabled;

-- name: DisableEntityExtension :one
INSERT INTO entity_extensions (kind, name, enabled)
VALUES (@kind, @name, false)
ON CONFLICT (kind, name) DO UPDATE
SET enabled = false, updated_at = now()
WHERE entity_extensions.enabled
RETURNING enabled;

-- name: Notify :exec
SELECT pg_notify(@channel::text, @payload::text);
