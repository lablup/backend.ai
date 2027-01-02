-- name: ListRegistrations :many
-- Every execution environment with the material of its credential, for the worker that builds
-- the runtimes. A credential that is not ready (a purge is under way) is left out, so the
-- environment has no credential. cluster_group_ids holds the resource group of an environment
-- without a node label key, and is empty when none belongs to it or the environment has a key.
SELECT e.id, e.name, e.kind, e.api_address, e.ca_bundle, e.credential_id, e.namespace,
    ARRAY(SELECT g.id FROM resource_groups g WHERE g.execution_environment_id = e.id AND e.node_label_key IS NULL)::uuid[] AS cluster_group_ids,
    e.data_gid, e.node_label_key, e.created_at, e.updated_at, e.gpu_driver, e.gpu_device_class, e.gpu_memory_capacity, e.gpu_device_attributes, e.entrypoint_image, e.kernel_service_account, e.volume_pvc_prefix, e.cluster_domain, e.disable_pod_groups, e.network_isolation, e.gateway_namespace, e.gpu_model_attribute, e.gpu_generation_attribute, e.gpu_uuid_attribute,
    c.type AS credential_kind, c.settings AS credential_settings, c.secret AS credential_secret,
    c.updated_at AS credential_updated_at
FROM execution_environments e
LEFT JOIN credentials c ON c.id = e.credential_id AND c.state = 'ready'
ORDER BY e.id;

-- name: RecordCapabilities :exec
-- What the environment can do, written when it differs.
UPDATE execution_environments
SET capabilities = @capabilities::jsonb
WHERE id = @id AND capabilities IS DISTINCT FROM @capabilities::jsonb;
