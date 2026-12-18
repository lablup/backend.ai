-- name: ListRegistrations :many
-- Every execution environment with the material of its credential, for the worker that builds
-- the runtimes. A credential that is not ready (a purge is under way) is left out, so the
-- environment has no credential.
SELECT e.id, e.name, e.kind, e.api_address, e.ca_bundle, e.credential_id, e.namespace, e.resource_group_id,
    e.data_gid, e.node_pool_label, e.created_at, e.updated_at, e.gpu_driver, e.gpu_device_class, e.gpu_memory_capacity, e.gpu_device_classes, e.gpu_device_attributes, e.entrypoint_image, e.kernel_service_account, e.volume_pvc_prefix, e.cluster_domain, e.disable_pod_groups,
    c.type AS credential_kind, c.settings AS credential_settings, c.secret AS credential_secret,
    c.updated_at AS credential_updated_at, g.name AS resource_group_name
FROM execution_environments e
JOIN resource_groups g ON g.id = e.resource_group_id
LEFT JOIN credentials c ON c.id = e.credential_id AND c.state = 'ready'
ORDER BY e.id;
