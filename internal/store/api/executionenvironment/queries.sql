-- name: CreateExecutionEnvironment :one
INSERT INTO execution_environments (name, kind, api_address, ca_bundle, credential_id, namespace, resource_group_id, data_gid, node_pool_label)
VALUES (@name, @kind, sqlc.narg(api_address), sqlc.narg(ca_bundle), sqlc.narg(credential_id), sqlc.narg(namespace), @resource_group_id, sqlc.narg(data_gid), sqlc.narg(node_pool_label))
RETURNING id, name, kind, api_address, ca_bundle, credential_id, namespace, resource_group_id, data_gid, node_pool_label, created_at, updated_at;

-- name: GetExecutionEnvironment :one
SELECT id, name, kind, api_address, ca_bundle, credential_id, namespace, resource_group_id, data_gid, node_pool_label, created_at, updated_at
FROM execution_environments
WHERE id = @id;

-- name: LockExecutionEnvironment :one
SELECT id, name, kind, api_address, ca_bundle, credential_id, namespace, resource_group_id, data_gid, node_pool_label, created_at, updated_at
FROM execution_environments
WHERE id = @id
FOR UPDATE;

-- name: UpdateExecutionEnvironment :one
UPDATE execution_environments
SET api_address = COALESCE(sqlc.narg(api_address)::text, api_address),
    ca_bundle = CASE
        WHEN @clear_ca_bundle::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(ca_bundle)::text, ca_bundle)
    END,
    credential_id = COALESCE(sqlc.narg(credential_id)::uuid, credential_id),
    namespace = COALESCE(sqlc.narg(namespace)::varchar, namespace),
    resource_group_id = COALESCE(sqlc.narg(resource_group_id)::uuid, resource_group_id),
    data_gid = CASE
        WHEN @clear_data_gid::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(data_gid)::integer, data_gid)
    END,
    node_pool_label = CASE
        WHEN @clear_node_pool_label::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(node_pool_label)::text, node_pool_label)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, kind, api_address, ca_bundle, credential_id, namespace, resource_group_id, data_gid, node_pool_label, created_at, updated_at;

-- name: PurgeExecutionEnvironment :execrows
DELETE FROM execution_environments
WHERE id = @id;

-- name: ExecutionEnvironmentInUse :one
-- An agent the environment reported, with the kernels placed on it, keeps the environment.
SELECT EXISTS (SELECT 1 FROM agents x WHERE x.execution_environment_id = @id);

-- name: DeleteExecutionEnvironmentLease :exec
-- The lease row of a purged environment: nobody holds it any more.
DELETE FROM leases WHERE name = @name;

-- name: GetCredentialType :one
SELECT type
FROM credentials
WHERE id = @id AND state = 'ready';
