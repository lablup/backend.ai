-- name: CreateStorageNamespace :one
INSERT INTO storage_namespaces (artifact_storage_id, namespace)
VALUES (@artifact_storage_id, @namespace)
RETURNING id, artifact_storage_id, namespace, created_at, updated_at;

-- name: GetStorageNamespace :one
SELECT id, artifact_storage_id, namespace, created_at, updated_at
FROM storage_namespaces
WHERE id = @id;

-- name: LockStorageNamespace :one
SELECT id, artifact_storage_id, namespace, created_at, updated_at
FROM storage_namespaces
WHERE id = @id
FOR UPDATE;

-- name: PurgeStorageNamespace :execrows
DELETE FROM storage_namespaces
WHERE id = @id;

-- name: ShareArtifactStorageType :one
SELECT type
FROM artifact_storages
WHERE id = @id
FOR SHARE;
