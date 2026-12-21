-- name: CreateStoragePolicy :one
INSERT INTO storage_policies (name, max_vfolder_count, max_quota_scope_size, permissions)
VALUES (@name, sqlc.narg(max_vfolder_count), sqlc.narg(max_quota_scope_size), @permissions::varchar[])
RETURNING id, name, max_vfolder_count, max_quota_scope_size, permissions, is_user_default, is_project_default, created_at, updated_at;

-- name: GetStoragePolicy :one
SELECT id, name, max_vfolder_count, max_quota_scope_size, permissions, is_user_default, is_project_default, created_at, updated_at
FROM storage_policies
WHERE id = @id;

-- name: LockStoragePolicy :one
SELECT id, name, max_vfolder_count, max_quota_scope_size, permissions, is_user_default, is_project_default, created_at, updated_at
FROM storage_policies
WHERE id = @id
FOR UPDATE;

-- name: UpdateStoragePolicy :one
UPDATE storage_policies
SET max_vfolder_count = CASE
        WHEN @clear_max_vfolder_count::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(max_vfolder_count)::int, max_vfolder_count)
    END,
    max_quota_scope_size = CASE
        WHEN @clear_max_quota_scope_size::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(max_quota_scope_size)::bigint, max_quota_scope_size)
    END,
    permissions = COALESCE(sqlc.narg(permissions)::varchar[], permissions),
    is_user_default = COALESCE(sqlc.narg(is_user_default)::boolean, is_user_default),
    is_project_default = COALESCE(sqlc.narg(is_project_default)::boolean, is_project_default),
    updated_at = now()
WHERE id = @id
RETURNING id, name, max_vfolder_count, max_quota_scope_size, permissions, is_user_default, is_project_default, created_at, updated_at;

-- name: LockStoragePolicyDefault :exec
SELECT pg_advisory_xact_lock(@key::bigint);

-- name: ClearUserDefaultStoragePolicy :many
UPDATE storage_policies
SET is_user_default = false,
    updated_at = now()
WHERE is_user_default AND id <> @except_id
RETURNING id;

-- name: ClearProjectDefaultStoragePolicy :many
UPDATE storage_policies
SET is_project_default = false,
    updated_at = now()
WHERE is_project_default AND id <> @except_id
RETURNING id;

-- name: DeleteStoragePolicy :execrows
DELETE FROM storage_policies
WHERE id = @id;

-- name: StoragePolicyInUse :one
SELECT EXISTS (SELECT 1 FROM users x WHERE x.storage_policy_id = @id)
    OR EXISTS (SELECT 1 FROM projects x WHERE x.storage_policy_id = @id)
    OR EXISTS (SELECT 1 FROM domains x WHERE x.storage_policy_id = @id)
    OR EXISTS (SELECT 1 FROM user_storage_group_assignments x WHERE x.storage_policy_id = @id)
    OR EXISTS (SELECT 1 FROM project_storage_group_assignments x WHERE x.storage_policy_id = @id)
    OR EXISTS (SELECT 1 FROM domain_storage_group_assignments x WHERE x.storage_policy_id = @id);

-- name: StoragePolicyIsDefault :one
SELECT EXISTS (SELECT 1 FROM storage_policies WHERE id = @id AND (is_user_default OR is_project_default))::boolean;
