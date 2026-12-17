-- name: WorkerKeys :many
-- The worker keys of a Storage Proxy, one row per version, in the stored encrypted form.
SELECT k.version, k.encrypted_key
FROM storage_proxy_worker_keys k
WHERE k.storage_proxy_id = @storage_proxy_id
ORDER BY k.version;

-- name: InsertWorkerKey :execrows
-- A version that exists stays as it is.
INSERT INTO storage_proxy_worker_keys (storage_proxy_id, version, encrypted_key)
VALUES (@storage_proxy_id, @version, @encrypted_key)
ON CONFLICT (storage_proxy_id, version) DO NOTHING;

-- name: WorkerKeyVersions :many
-- The versions of the worker keys, with no key: all of them, or the ones of a Storage Proxy.
SELECT k.storage_proxy_id, k.version, k.created_at
FROM storage_proxy_worker_keys k
WHERE (sqlc.narg(storage_proxy_id)::uuid IS NULL OR k.storage_proxy_id = sqlc.narg(storage_proxy_id)::uuid)
ORDER BY k.storage_proxy_id, k.version;
