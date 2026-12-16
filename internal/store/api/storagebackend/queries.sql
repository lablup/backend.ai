-- name: GetStorageBackend :one
SELECT id, name, storage_backend_type_id, created_at, updated_at
FROM storage_backends
WHERE id = @id;

-- name: GetStorageBackendType :one
SELECT id, name, capabilities, created_at, updated_at
FROM storage_backend_types
WHERE id = @id;
