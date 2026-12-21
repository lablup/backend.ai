-- name: GetArtifactRevision :one
SELECT id, artifact_id, version, readme, size_bytes, digest, desired_state, state, remote_state, remote_revision_id, import_id, target_vfolder_id, storage_prefix, storage_namespace_id, verification_result, source_created_at, source_updated_at, created_at, updated_at
FROM artifact_revisions
WHERE id = @id;

-- name: LockArtifactRevision :one
SELECT id, artifact_id, version, readme, size_bytes, digest, desired_state, state, remote_state, remote_revision_id, import_id, target_vfolder_id, storage_prefix, storage_namespace_id, verification_result, source_created_at, source_updated_at, created_at, updated_at
FROM artifact_revisions
WHERE id = @id
FOR UPDATE;

-- name: ListRevisionOwners :many
SELECT id, artifact_id
FROM artifact_revisions
WHERE id = ANY(@ids::uuid[]);

-- name: GetArtifactState :one
SELECT state
FROM artifacts
WHERE id = @id
FOR SHARE;

-- name: GetDefaultStorageNamespace :one
SELECT n.id
FROM storage_namespaces n
JOIN artifact_storages s ON s.id = n.artifact_storage_id
WHERE s.is_default
ORDER BY n.namespace, n.id
LIMIT 1;

-- name: RequestImport :one
UPDATE artifact_revisions
SET import_id = @import_id::uuid,
    target_vfolder_id = sqlc.narg(target_vfolder_id),
    storage_namespace_id = sqlc.narg(storage_namespace_id),
    storage_prefix = sqlc.narg(storage_prefix),
    import_credential_id = sqlc.narg(import_credential_id),
    desired_state = 'available',
    state = 'scanned',
    updated_at = now()
WHERE id = @id
RETURNING id, artifact_id, version, readme, size_bytes, digest, desired_state, state, remote_state, remote_revision_id, import_id, target_vfolder_id, storage_prefix, storage_namespace_id, verification_result, source_created_at, source_updated_at, created_at, updated_at;

-- name: SetRevisionDesired :one
-- Withdrawing the request (a NULL desired_state) lets go of the credential the import named.
UPDATE artifact_revisions
SET desired_state = sqlc.narg(desired_state)::text,
    import_credential_id = CASE WHEN sqlc.narg(desired_state)::text IS NULL THEN NULL ELSE import_credential_id END,
    updated_at = now()
WHERE id = @id
RETURNING id, artifact_id, version, readme, size_bytes, digest, desired_state, state, remote_state, remote_revision_id, import_id, target_vfolder_id, storage_prefix, storage_namespace_id, verification_result, source_created_at, source_updated_at, created_at, updated_at;

-- name: SetRevisionState :one
UPDATE artifact_revisions
SET state = @state::text,
    updated_at = now()
WHERE id = @id AND state = 'needs_approval'
RETURNING id, artifact_id, version, readme, size_bytes, digest, desired_state, state, remote_state, remote_revision_id, import_id, target_vfolder_id, storage_prefix, storage_namespace_id, verification_result, source_created_at, source_updated_at, created_at, updated_at;

-- name: ListRevisionsOfArtifacts :many
SELECT id
FROM artifact_revisions
WHERE artifact_id = ANY(@artifact_ids::uuid[]);

-- name: GetRevisionRegistryType :one
SELECT g.type
FROM artifact_revisions r
JOIN artifacts a ON a.id = r.artifact_id
JOIN artifact_registries g ON g.id = a.registry_id
WHERE r.id = @id;

-- name: GetCredentialType :one
-- The credential a write names, held with FOR KEY SHARE so a purge cannot delete it before the
-- commit. The caller refuses one whose purge is requested or under way.
SELECT type, state, desired_state
FROM credentials
WHERE id = @id
FOR KEY SHARE;
