-- name: CreateStorageProfile :one
INSERT INTO storage_profiles (name, default_storage_volume_id, default_mount_permission)
VALUES (@name, sqlc.narg(default_storage_volume_id), sqlc.narg(default_mount_permission))
RETURNING id, name, default_storage_volume_id, default_mount_permission, created_at, updated_at;

-- name: GetStorageProfile :one
SELECT id, name, default_storage_volume_id, default_mount_permission, created_at, updated_at
FROM storage_profiles
WHERE id = @id;

-- name: LockStorageProfile :one
SELECT id, name, default_storage_volume_id, default_mount_permission, created_at, updated_at
FROM storage_profiles
WHERE id = @id
FOR UPDATE;

-- name: UpdateStorageProfile :one
UPDATE storage_profiles
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    default_storage_volume_id = CASE
        WHEN @clear_default_storage_volume::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(default_storage_volume_id)::uuid, default_storage_volume_id)
    END,
    default_mount_permission = CASE
        WHEN @clear_default_mount_permission::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(default_mount_permission)::varchar, default_mount_permission)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, default_storage_volume_id, default_mount_permission, created_at, updated_at;

-- name: DeleteStorageProfile :execrows
DELETE FROM storage_profiles
WHERE id = @id;

-- name: StorageProfileInUse :one
SELECT EXISTS (SELECT 1 FROM users x WHERE x.storage_profile_id = @id)
    OR EXISTS (SELECT 1 FROM projects x WHERE x.storage_profile_id = @id)
    OR EXISTS (SELECT 1 FROM domains x WHERE x.storage_profile_id = @id)
    OR EXISTS (SELECT 1 FROM user_storage_group_assignments x WHERE x.storage_profile_id = @id)
    OR EXISTS (SELECT 1 FROM project_storage_group_assignments x WHERE x.storage_profile_id = @id)
    OR EXISTS (SELECT 1 FROM domain_storage_group_assignments x WHERE x.storage_profile_id = @id);
