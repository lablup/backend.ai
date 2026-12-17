-- name: ListRegistrations :many
-- Every execution environment with the name of its resource group and the material of its
-- credential, for the worker that builds the runtimes.
SELECT e.id, e.name, e.kind, e.api_address, e.ca_bundle, e.credential_id, e.namespace, e.resource_group_id,
    g.name AS resource_group_name, e.data_gid, e.node_pool_label, e.created_at, e.updated_at,
    c.type AS credential_kind, c.settings AS credential_settings, c.secret AS credential_secret
FROM execution_environments e
JOIN resource_groups g ON g.id = e.resource_group_id
LEFT JOIN credentials c ON c.id = e.credential_id
ORDER BY e.id;
