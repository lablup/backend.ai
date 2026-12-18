-- name: CreateArtifactStorage :one
INSERT INTO artifact_storages (name, type, settings, storage_proxy_name, credential_id, is_default)
VALUES (@name, @type, @settings::jsonb, @storage_proxy_name, sqlc.narg(credential_id), @is_default::boolean)
RETURNING id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at, is_default;

-- name: GetArtifactStorage :one
SELECT id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at, is_default
FROM artifact_storages
WHERE id = @id;

-- name: LockArtifactStorage :one
SELECT id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at, is_default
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
    is_default = COALESCE(sqlc.narg(is_default)::boolean, is_default),
    updated_at = now()
WHERE id = @id
RETURNING id, name, type, settings, storage_proxy_name, credential_id, created_at, updated_at, is_default;

-- name: LockDefaultArtifactStorage :exec
SELECT pg_advisory_xact_lock(@key::bigint);

-- name: ClearDefaultArtifactStorage :many
UPDATE artifact_storages
SET is_default = false,
    updated_at = now()
WHERE is_default AND id <> @except_id
RETURNING id;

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
