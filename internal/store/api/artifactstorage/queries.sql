-- name: CreateArtifactStorage :one
INSERT INTO artifact_storages (name, type, settings, storage_proxy_name, credential_id)
VALUES (@name, @type, @settings::jsonb, @storage_proxy_name, sqlc.narg(credential_id))
RETURNING id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at;

-- name: GetArtifactStorage :one
SELECT id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at
FROM artifact_storages
WHERE id = @id;

-- name: LockArtifactStorage :one
SELECT id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at
FROM artifact_storages
WHERE id = @id
FOR UPDATE;

-- name: UpdateArtifactStorage :one
UPDATE artifact_storages
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    storage_proxy_name = COALESCE(sqlc.narg(storage_proxy_name)::varchar, storage_proxy_name),
    credential_id = CASE
        WHEN @clear_credential::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(credential_id), credential_id)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at;

-- name: ArtifactStorageHasNamespaces :one
SELECT EXISTS (SELECT 1 FROM storage_namespaces WHERE artifact_storage_id = @id)::boolean;

-- name: PurgeArtifactStorage :execrows
DELETE FROM artifact_storages
WHERE id = @id;

-- name: ShareCredentialType :one
SELECT type
FROM credentials
WHERE id = @id AND desired_state IS NULL AND state = 'ready'
FOR SHARE;
