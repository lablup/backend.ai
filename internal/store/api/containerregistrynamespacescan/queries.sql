-- name: GetScan :one
SELECT id, namespace_id, reference, scanned_count, skipped_count, failed_count, COALESCE(desired_state, '')::text AS desired_state, state, created_at, updated_at
FROM container_registry_namespace_scans
WHERE id = @id;

-- name: GetScanOwner :one
SELECT namespace_id
FROM container_registry_namespace_scans
WHERE id = @id;

-- name: ShareScanTarget :one
-- The namespace and its server are read under a share lock, so a purge request waits for the
-- scan request.
SELECT n.namespace, n.webhook_secret_hash, n.state AS namespace_state, COALESCE(n.desired_state, '')::text AS namespace_desired_state,
    r.type, r.url, r.ssl_verify, r.state AS registry_state, COALESCE(r.desired_state, '')::text AS registry_desired_state
FROM container_registry_namespaces n
JOIN container_registries r ON r.id = n.registry_id
WHERE n.id = @id
FOR SHARE OF n, r;

-- name: ScanTypeEnabled :one
-- A type with no row of entity_extensions is turned on.
SELECT NOT EXISTS (
    SELECT 1 FROM entity_extensions WHERE kind = 'container_registry' AND name = @name AND NOT enabled
)::boolean AS enabled;

-- name: GetOpenWholeScan :one
SELECT id, namespace_id, reference, scanned_count, skipped_count, failed_count, COALESCE(desired_state, '')::text AS desired_state, state, created_at, updated_at
FROM container_registry_namespace_scans
WHERE namespace_id = @namespace_id AND reference IS NULL AND state IN ('pending', 'running');

-- name: InsertScan :one
-- A second whole scan of a namespace that has an unfinished one conflicts with the partial
-- unique index and inserts nothing.
INSERT INTO container_registry_namespace_scans (namespace_id, reference, desired_state, state)
VALUES (@namespace_id, sqlc.narg(reference)::varchar, 'succeeded', 'pending')
ON CONFLICT DO NOTHING
RETURNING id, namespace_id, reference, scanned_count, skipped_count, failed_count, COALESCE(desired_state, '')::text AS desired_state, state, created_at, updated_at;

-- name: GetWebhookTarget :one
-- A read of the check of a webhook, with no lock: it runs in a read-only transaction.
SELECT n.namespace, n.webhook_secret_hash, r.type
FROM container_registry_namespaces n
JOIN container_registries r ON r.id = n.registry_id
WHERE n.id = @id;
