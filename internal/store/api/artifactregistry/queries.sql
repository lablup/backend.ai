-- name: CreateArtifactRegistry :one
INSERT INTO artifact_registries (name, url, type, settings, credential_id)
VALUES (@name, @url, @type, @settings::jsonb, sqlc.narg(credential_id))
RETURNING id, name, type, url, settings, credential_id, created_at, updated_at;

-- name: GetArtifactRegistry :one
SELECT id, name, type, url, settings, credential_id, created_at, updated_at
FROM artifact_registries
WHERE id = @id;

-- name: LockArtifactRegistry :one
SELECT id, name, type, url, settings, credential_id, created_at, updated_at
FROM artifact_registries
WHERE id = @id
FOR UPDATE;

-- name: UpdateArtifactRegistry :one
UPDATE artifact_registries
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    url = COALESCE(sqlc.narg(url)::varchar, url),
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    updated_at = now()
WHERE id = @id
RETURNING id, name, type, url, settings, credential_id, created_at, updated_at;

-- name: SetArtifactRegistryCredential :one
UPDATE artifact_registries
SET credential_id = sqlc.narg(credential_id),
    updated_at = now()
WHERE id = @id
RETURNING id, name, type, url, settings, credential_id, created_at, updated_at;

-- name: DeleteArtifactRegistry :execrows
DELETE FROM artifact_registries
WHERE id = @id;

-- name: GetCredentialType :one
-- The credential a write names, held with FOR KEY SHARE so a purge cannot delete it before the
-- commit. The caller refuses one whose purge is requested or under way.
SELECT type, state, desired_state
FROM credentials
WHERE id = @id
FOR KEY SHARE;

-- name: CreateArtifactRegistryScan :one
INSERT INTO artifact_registry_scans (artifact_registry_id, options, desired_state, state)
VALUES (@artifact_registry_id, @options::jsonb, 'succeeded', 'pending')
RETURNING id, artifact_registry_id, options, desired_state, state, created_at, updated_at;

-- name: GetArtifactRegistryScan :one
SELECT id, artifact_registry_id, options, desired_state, state, created_at, updated_at
FROM artifact_registry_scans
WHERE id = @id;

-- name: HasActiveScan :one
SELECT EXISTS (
    SELECT 1 FROM artifact_registry_scans
    WHERE artifact_registry_id = @artifact_registry_id AND state IN ('pending', 'running')
) AS active;

-- name: ListScanOwners :many
SELECT id, artifact_registry_id
FROM artifact_registry_scans
WHERE id = ANY(@ids::uuid[]);
