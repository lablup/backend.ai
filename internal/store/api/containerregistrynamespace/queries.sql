-- name: CreateContainerRegistryNamespace :one
INSERT INTO container_registry_namespaces (registry_id, namespace, settings, is_global)
VALUES (@registry_id, @namespace, @settings::jsonb, @is_global)
RETURNING id, registry_id, namespace, settings, (webhook_secret_hash IS NOT NULL)::boolean AS has_webhook_secret, is_global, desired_state, state, created_at, updated_at;

-- name: GetContainerRegistryNamespace :one
SELECT id, registry_id, namespace, settings, (webhook_secret_hash IS NOT NULL)::boolean AS has_webhook_secret, is_global, desired_state, state, created_at, updated_at
FROM container_registry_namespaces
WHERE id = @id;

-- name: UpdateContainerRegistryNamespace :one
UPDATE container_registry_namespaces
SET namespace = COALESCE(sqlc.narg(namespace)::varchar, namespace),
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, registry_id, namespace, settings, (webhook_secret_hash IS NOT NULL)::boolean AS has_webhook_secret, is_global, desired_state, state, created_at, updated_at;

-- name: UpdateContainerRegistryNamespaceIsGlobal :one
UPDATE container_registry_namespaces
SET is_global = @is_global,
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, registry_id, namespace, settings, (webhook_secret_hash IS NOT NULL)::boolean AS has_webhook_secret, is_global, desired_state, state, created_at, updated_at;

-- name: ShareContainerRegistry :one
SELECT desired_state, state, type
FROM container_registries
WHERE id = @id
FOR SHARE;

-- name: GetContainerRegistryTypeOfNamespace :one
SELECT r.type
FROM container_registry_namespaces n
JOIN container_registries r ON r.id = n.registry_id
WHERE n.id = @id;
