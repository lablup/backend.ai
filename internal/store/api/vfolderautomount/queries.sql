-- name: CreateVFolderAutoMount :one
INSERT INTO vfolder_auto_mounts (project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state)
VALUES (sqlc.narg(project_id), sqlc.narg(user_id), @vfolder_id, @mount_destination, @subpath, @mount_permission, 'ready')
RETURNING id, project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state, created_at, updated_at, deleted_at;

-- name: GetVFolderAutoMount :one
SELECT id, project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state, created_at, updated_at, deleted_at
FROM vfolder_auto_mounts
WHERE id = @id;

-- name: LockVFolderAutoMount :one
SELECT id, project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state, created_at, updated_at, deleted_at
FROM vfolder_auto_mounts
WHERE id = @id
FOR UPDATE;

-- name: UpdateVFolderAutoMount :one
UPDATE vfolder_auto_mounts
SET mount_destination = COALESCE(sqlc.narg(mount_destination)::text, mount_destination),
    subpath = COALESCE(sqlc.narg(subpath)::text, subpath),
    mount_permission = COALESCE(sqlc.narg(mount_permission)::text, mount_permission),
    updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id, project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state, created_at, updated_at, deleted_at;

-- name: SoftDeleteVFolderAutoMount :one
UPDATE vfolder_auto_mounts
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id, project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state, created_at, updated_at, deleted_at;

-- name: RestoreVFolderAutoMount :one
UPDATE vfolder_auto_mounts
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE vfolder_auto_mounts.id = @id AND state = 'deleted'
  AND EXISTS (SELECT 1 FROM vfolders v WHERE v.id = vfolder_auto_mounts.vfolder_id AND v.state = 'ready' FOR SHARE)
RETURNING id, project_id, user_id, vfolder_id, mount_destination, subpath, mount_permission, state, created_at, updated_at, deleted_at;

-- name: DeleteVFolderAutoMount :execrows
DELETE FROM vfolder_auto_mounts
WHERE id = @id AND state = 'deleted';

-- name: LockVFolderOfAutoMount :one
-- The state and the project of the vfolder, held until the end of the transaction.
SELECT project_id, state
FROM vfolders
WHERE id = @id
FOR SHARE;

-- name: PersonalProjectOfUser :one
SELECT id
FROM projects
WHERE type = 'personal' AND creator_id = @user_id;
