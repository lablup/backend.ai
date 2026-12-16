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

-- name: GetProjectForRelation :one
SELECT state, desired_state
FROM projects
WHERE id = @id;

-- name: InsertProjectRegistryRelation :execrows
INSERT INTO project_container_registry_relations (project_id, namespace_id, is_default)
VALUES (@project_id, @namespace_id, @is_default)
ON CONFLICT (project_id, namespace_id) DO NOTHING;

-- name: DeleteProjectRegistryRelation :execrows
DELETE FROM project_container_registry_relations
WHERE project_id = @project_id AND namespace_id = @namespace_id;

-- name: GetProjectRegistryRelation :one
SELECT is_default
FROM project_container_registry_relations
WHERE project_id = @project_id AND namespace_id = @namespace_id;

-- name: LockProjectForDefault :one
-- Two changes of the default of a project wait for each other.
SELECT id
FROM projects
WHERE id = @id
FOR NO KEY UPDATE;

-- name: ProjectHasOtherDefault :one
SELECT EXISTS (
    SELECT 1
    FROM project_container_registry_relations
    WHERE project_id = @project_id AND is_default AND namespace_id <> @namespace_id
)::boolean AS taken;

-- name: ClearProjectDefaults :execrows
UPDATE project_container_registry_relations
SET is_default = false
WHERE project_id = @project_id AND is_default AND namespace_id <> @namespace_id;

-- name: SetProjectRegistryDefault :execrows
UPDATE project_container_registry_relations
SET is_default = @is_default
WHERE project_id = @project_id AND namespace_id = @namespace_id;

-- name: ListRelatedProjectNamespaces :many
SELECT DISTINCT namespace_id
FROM project_container_registry_relations
WHERE project_id = ANY(@project_ids::uuid[])
    AND (cardinality(@included::uuid[]) = 0 OR namespace_id = ANY(@included::uuid[]))
    AND NOT (namespace_id = ANY(@excluded::uuid[]));

-- name: ListRelatedNamespaceProjects :many
SELECT DISTINCT project_id
FROM project_container_registry_relations
WHERE namespace_id = ANY(@namespace_ids::uuid[])
    AND (cardinality(@included::uuid[]) = 0 OR project_id = ANY(@included::uuid[]))
    AND NOT (project_id = ANY(@excluded::uuid[]));

-- name: IssueContainerRegistryNamespaceWebhookSecret :one
UPDATE container_registry_namespaces
SET webhook_secret_hash = @webhook_secret_hash,
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, registry_id, namespace, settings, (webhook_secret_hash IS NOT NULL)::boolean AS has_webhook_secret, is_global, desired_state, state, created_at, updated_at;

-- name: GetContainerRegistryNamespaceTarget :one
SELECT n.namespace, n.settings AS namespace_settings, n.state AS namespace_state, COALESCE(n.desired_state, '')::text AS namespace_desired_state,
    r.type, r.url, r.ssl_verify, r.settings AS server_settings
FROM container_registry_namespaces n
JOIN container_registries r ON r.id = n.registry_id
WHERE n.id = @id;

-- name: RequestPurgeContainerRegistryNamespace :one
UPDATE container_registry_namespaces
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state = 'ready'
RETURNING id, registry_id, namespace, settings, (webhook_secret_hash IS NOT NULL)::boolean AS has_webhook_secret, is_global, desired_state, state, created_at, updated_at;

-- name: ListProjectsOfDomains :many
SELECT id
FROM projects
WHERE domain_id = ANY(@domain_ids::uuid[]);

-- name: ListNamespaceIDsOfRegistries :many
SELECT id
FROM container_registry_namespaces
WHERE registry_id = ANY(@registry_ids::uuid[])
    AND (cardinality(@included::uuid[]) = 0 OR id = ANY(@included::uuid[]))
    AND NOT (id = ANY(@excluded::uuid[]));

-- name: ListNamespaceIDsOfCredentials :many
SELECT DISTINCT namespace_id
FROM container_registry_credential_namespaces
WHERE credential_id = ANY(@credential_ids::uuid[])
    AND (cardinality(@included::uuid[]) = 0 OR namespace_id = ANY(@included::uuid[]))
    AND NOT (namespace_id = ANY(@excluded::uuid[]));
