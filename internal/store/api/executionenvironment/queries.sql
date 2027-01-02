-- name: CreateExecutionEnvironment :one
INSERT INTO execution_environments (name, kind, api_address, ca_bundle, credential_id, namespace, data_gid, gpu_driver, gpu_device_class, gpu_memory_capacity, gpu_device_attributes, entrypoint_image, kernel_service_account, volume_pvc_prefix, cluster_domain, disable_pod_groups, network_isolation, gateway_namespace, node_label_key, gpu_model_attribute, gpu_generation_attribute, gpu_uuid_attribute)
VALUES (@name, @kind, sqlc.narg(api_address), sqlc.narg(ca_bundle), sqlc.narg(credential_id), sqlc.narg(namespace), sqlc.narg(data_gid), sqlc.narg(gpu_driver), sqlc.narg(gpu_device_class), sqlc.narg(gpu_memory_capacity), sqlc.narg(gpu_device_attributes), sqlc.narg(entrypoint_image), sqlc.narg(kernel_service_account), sqlc.narg(volume_pvc_prefix), sqlc.narg(cluster_domain), @disable_pod_groups, @network_isolation, sqlc.narg(gateway_namespace), sqlc.narg(node_label_key), sqlc.narg(gpu_model_attribute), sqlc.narg(gpu_generation_attribute), sqlc.narg(gpu_uuid_attribute))
RETURNING id, name, kind, api_address, ca_bundle, credential_id, namespace, data_gid, created_at, updated_at, gpu_driver, gpu_device_class, gpu_memory_capacity, gpu_device_attributes, entrypoint_image, kernel_service_account, volume_pvc_prefix, cluster_domain, disable_pod_groups, network_isolation, gateway_namespace, node_label_key, gpu_model_attribute, gpu_generation_attribute, gpu_uuid_attribute, capabilities;

-- name: GetExecutionEnvironment :one
SELECT id, name, kind, api_address, ca_bundle, credential_id, namespace, data_gid, created_at, updated_at, gpu_driver, gpu_device_class, gpu_memory_capacity, gpu_device_attributes, entrypoint_image, kernel_service_account, volume_pvc_prefix, cluster_domain, disable_pod_groups, network_isolation, gateway_namespace, node_label_key, gpu_model_attribute, gpu_generation_attribute, gpu_uuid_attribute, capabilities
FROM execution_environments
WHERE id = @id;

-- name: LockExecutionEnvironment :one
SELECT id, name, kind, api_address, ca_bundle, credential_id, namespace, data_gid, created_at, updated_at, gpu_driver, gpu_device_class, gpu_memory_capacity, gpu_device_attributes, entrypoint_image, kernel_service_account, volume_pvc_prefix, cluster_domain, disable_pod_groups, network_isolation, gateway_namespace, node_label_key, gpu_model_attribute, gpu_generation_attribute, gpu_uuid_attribute, capabilities
FROM execution_environments
WHERE id = @id
FOR UPDATE;

-- name: LockExecutionEnvironmentCluster :one
-- The lock of an update. It does not block the foreign key check of an agent that the worker registers.
SELECT kind, node_label_key, namespace
FROM execution_environments
WHERE id = @id
FOR NO KEY UPDATE;

-- name: UpdateExecutionEnvironment :one
UPDATE execution_environments
SET api_address = COALESCE(sqlc.narg(api_address)::text, api_address),
    ca_bundle = CASE
        WHEN @clear_ca_bundle::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(ca_bundle)::text, ca_bundle)
    END,
    credential_id = COALESCE(sqlc.narg(credential_id)::uuid, credential_id),
    namespace = COALESCE(sqlc.narg(namespace)::varchar, namespace),
    data_gid = CASE
        WHEN @clear_data_gid::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(data_gid)::integer, data_gid)
    END,
    gpu_driver = CASE
        WHEN @clear_gpu_driver::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_driver)::text, gpu_driver)
    END,
    gpu_device_class = CASE
        WHEN @clear_gpu_device_class::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_device_class)::text, gpu_device_class)
    END,
    gpu_memory_capacity = CASE
        WHEN @clear_gpu_memory_capacity::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_memory_capacity)::text, gpu_memory_capacity)
    END,
    gpu_model_attribute = CASE
        WHEN @clear_gpu_model_attribute::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_model_attribute)::text, gpu_model_attribute)
    END,
    gpu_generation_attribute = CASE
        WHEN @clear_gpu_generation_attribute::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_generation_attribute)::text, gpu_generation_attribute)
    END,
    gpu_uuid_attribute = CASE
        WHEN @clear_gpu_uuid_attribute::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_uuid_attribute)::text, gpu_uuid_attribute)
    END,
    gpu_device_attributes = CASE
        WHEN @clear_gpu_device_attributes::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gpu_device_attributes)::jsonb, gpu_device_attributes)
    END,
    entrypoint_image = CASE
        WHEN @clear_entrypoint_image::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(entrypoint_image)::text, entrypoint_image)
    END,
    kernel_service_account = CASE
        WHEN @clear_kernel_service_account::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(kernel_service_account)::text, kernel_service_account)
    END,
    volume_pvc_prefix = CASE
        WHEN @clear_volume_pvc_prefix::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(volume_pvc_prefix)::text, volume_pvc_prefix)
    END,
    cluster_domain = CASE
        WHEN @clear_cluster_domain::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(cluster_domain)::text, cluster_domain)
    END,
    gateway_namespace = CASE
        WHEN @clear_gateway_namespace::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(gateway_namespace)::text, gateway_namespace)
    END,
    node_label_key = CASE
        WHEN @set_node_label_key::boolean THEN sqlc.narg(node_label_key)::text
        ELSE node_label_key
    END,
    disable_pod_groups = COALESCE(sqlc.narg(disable_pod_groups)::boolean, disable_pod_groups),
    network_isolation = COALESCE(sqlc.narg(network_isolation)::boolean, network_isolation),
    updated_at = now()
WHERE id = @id
RETURNING id, name, kind, api_address, ca_bundle, credential_id, namespace, data_gid, created_at, updated_at, gpu_driver, gpu_device_class, gpu_memory_capacity, gpu_device_attributes, entrypoint_image, kernel_service_account, volume_pvc_prefix, cluster_domain, disable_pod_groups, network_isolation, gateway_namespace, node_label_key, gpu_model_attribute, gpu_generation_attribute, gpu_uuid_attribute, capabilities;

-- name: PurgeExecutionEnvironment :execrows
DELETE FROM execution_environments
WHERE id = @id;

-- name: ExecutionEnvironmentHasResourceGroup :one
SELECT EXISTS (SELECT 1 FROM resource_groups WHERE execution_environment_id = @id);

-- name: ExecutionEnvironmentHasLabelValues :one
SELECT EXISTS (SELECT 1 FROM resource_group_node_label_values WHERE execution_environment_id = @id);

-- name: ExecutionEnvironmentInUse :one
-- An agent the environment reported, with the kernels placed on it, keeps the environment.
SELECT EXISTS (SELECT 1 FROM agents x WHERE x.execution_environment_id = @id);

-- name: GetCredentialType :one
SELECT type
FROM credentials
WHERE id = @id AND state = 'ready';
