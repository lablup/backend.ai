-- name: CreateArtifactRegistry :one
INSERT INTO artifact_registries (name, url, type, settings, credential_id)
VALUES (@name, @url, @type, @settings::jsonb, sqlc.narg(credential_id))
RETURNING id, name, type, url, settings, credential_id, created_at, updated_at;

-- name: GetArtifactRegistry :one
SELECT id, name, type, url, settings, credential_id, created_at, updated_at
FROM artifact_registries
WHERE id = @id;

-- name: ListArtifactRegistryIDs :many
SELECT id
FROM artifact_registries;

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
INSERT INTO artifact_registry_scans (artifact_registry_id, options, credential_id, import_requested, target_vfolder_requested, target_vfolder_id, desired_state, state)
VALUES (@artifact_registry_id, @options::jsonb, sqlc.narg(credential_id), @import_requested::boolean, sqlc.narg(target_vfolder_id)::uuid IS NOT NULL, sqlc.narg(target_vfolder_id), 'succeeded', 'pending')
RETURNING id, artifact_registry_id, options, desired_state, state, created_at, updated_at, credential_id, import_requested, target_vfolder_requested, target_vfolder_id, artifact_revision_id;

-- name: GetArtifactRegistryScan :one
SELECT id, artifact_registry_id, options, desired_state, state, created_at, updated_at, credential_id, import_requested, target_vfolder_requested, target_vfolder_id, artifact_revision_id
FROM artifact_registry_scans
WHERE id = @id;

-- name: HasActiveScan :one
-- A scan of the registry that does not import and has not finished.
SELECT EXISTS (
    SELECT 1 FROM artifact_registry_scans
    WHERE artifact_registry_id = @artifact_registry_id AND state IN ('pending', 'running') AND NOT import_requested
) AS active;

-- name: HasActiveModelImport :one
-- An import of the model of the registry that has not finished, the model id without regard to case.
SELECT EXISTS (
    SELECT 1 FROM artifact_registry_scans
    WHERE artifact_registry_id = @artifact_registry_id AND state IN ('pending', 'running') AND import_requested
        AND lower((options -> 'models' -> 0) ->> 'model_id') = lower(@model_id::text)
) AS active;

-- name: ListScanOwners :many
SELECT id, artifact_registry_id
FROM artifact_registry_scans
WHERE id = ANY(@ids::uuid[]);
