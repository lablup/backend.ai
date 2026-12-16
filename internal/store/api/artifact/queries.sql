-- name: GetArtifact :one
SELECT id, type, name, registry_id, source_registry_type, source_registry_id, description, readonly, extra, state, deleted_at, scanned_at, created_at, updated_at
FROM artifacts
WHERE id = @id;

-- name: LockArtifact :one
SELECT id, type, name, registry_id, source_registry_type, source_registry_id, description, readonly, extra, state, deleted_at, scanned_at, created_at, updated_at
FROM artifacts
WHERE id = @id
FOR UPDATE;

-- name: UpdateArtifact :one
UPDATE artifacts
SET description = CASE WHEN @set_description::boolean THEN sqlc.narg(description)::text ELSE description END,
    readonly = COALESCE(sqlc.narg(readonly)::boolean, readonly),
    updated_at = now()
WHERE id = @id
RETURNING id, type, name, registry_id, source_registry_type, source_registry_id, description, readonly, extra, state, deleted_at, scanned_at, created_at, updated_at;

-- name: SoftDeleteArtifact :one
UPDATE artifacts
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id, type, name, registry_id, source_registry_type, source_registry_id, description, readonly, extra, state, deleted_at, scanned_at, created_at, updated_at;

-- name: RestoreArtifact :one
UPDATE artifacts
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted'
RETURNING id, type, name, registry_id, source_registry_type, source_registry_id, description, readonly, extra, state, deleted_at, scanned_at, created_at, updated_at;

-- name: CountBusyRevisions :one
SELECT count(*)::bigint AS busy
FROM artifact_revisions
WHERE artifact_id = @artifact_id AND (state <> 'scanned' OR desired_state IS NOT NULL);

-- name: DeleteArtifact :execrows
DELETE FROM artifacts
WHERE id = @id;

-- name: ListArtifactsOfRegistries :many
SELECT id
FROM artifacts
WHERE registry_id = ANY(@registry_ids::uuid[]);
