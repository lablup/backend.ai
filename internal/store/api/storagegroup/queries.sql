-- name: CreateStorageGroup :one
INSERT INTO storage_groups (name)
VALUES (@name)
RETURNING id, name, created_at, updated_at;

-- name: GetStorageGroup :one
SELECT id, name, created_at, updated_at
FROM storage_groups
WHERE id = @id;

-- name: LockStorageGroup :one
SELECT id, name, created_at, updated_at
FROM storage_groups
WHERE id = @id
FOR UPDATE;

-- name: UpdateStorageGroup :one
UPDATE storage_groups
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    updated_at = now()
WHERE id = @id
RETURNING id, name, created_at, updated_at;

-- name: DeleteStorageGroup :execrows
DELETE FROM storage_groups
WHERE id = @id;

-- name: StorageGroupInUse :one
SELECT EXISTS (SELECT 1 FROM storage_volumes x WHERE x.storage_group_id = @id)
    OR EXISTS (SELECT 1 FROM user_storage_group_assignments x WHERE x.storage_group_id = @id)
    OR EXISTS (SELECT 1 FROM project_storage_group_assignments x WHERE x.storage_group_id = @id)
    OR EXISTS (SELECT 1 FROM domain_storage_group_assignments x WHERE x.storage_group_id = @id);

-- name: ExistingStorageGroups :many
SELECT id FROM storage_groups WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: ExistingStoragePolicies :many
SELECT id FROM storage_policies WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: ExistingStorageProfiles :many
SELECT id FROM storage_profiles WHERE id = ANY(@ids::uuid[]) ORDER BY id FOR KEY SHARE;

-- name: LockUser :one
SELECT id, storage_policy_id, storage_profile_id FROM users WHERE id = @id FOR NO KEY UPDATE;

-- name: LockProject :one
SELECT id, storage_policy_id, storage_profile_id FROM projects WHERE id = @id FOR NO KEY UPDATE;

-- name: LockDomain :one
SELECT id, storage_policy_id, storage_profile_id FROM domains WHERE id = @id FOR NO KEY UPDATE;

-- name: ListUserStorageGroupAssignments :many
SELECT user_id, storage_group_id, storage_policy_id, storage_profile_id, created_at, updated_at
FROM user_storage_group_assignments
WHERE user_id = @user_id
ORDER BY storage_group_id;

-- name: UpsertUserStorageGroupAssignment :exec
INSERT INTO user_storage_group_assignments (user_id, storage_group_id, storage_policy_id, storage_profile_id)
VALUES (@user_id, @storage_group_id, sqlc.narg(storage_policy_id), sqlc.narg(storage_profile_id))
ON CONFLICT (user_id, storage_group_id) DO UPDATE
SET storage_policy_id = EXCLUDED.storage_policy_id,
    storage_profile_id = EXCLUDED.storage_profile_id,
    updated_at = now();

-- name: DeleteUserStorageGroupAssignmentsExcept :execrows
DELETE FROM user_storage_group_assignments
WHERE user_id = @user_id
    AND NOT (storage_group_id = ANY(@keep::uuid[]));

-- name: ListProjectStorageGroupAssignments :many
SELECT project_id, storage_group_id, storage_policy_id, storage_profile_id, created_at, updated_at
FROM project_storage_group_assignments
WHERE project_id = @project_id
ORDER BY storage_group_id;

-- name: UpsertProjectStorageGroupAssignment :exec
INSERT INTO project_storage_group_assignments (project_id, storage_group_id, storage_policy_id, storage_profile_id)
VALUES (@project_id, @storage_group_id, sqlc.narg(storage_policy_id), sqlc.narg(storage_profile_id))
ON CONFLICT (project_id, storage_group_id) DO UPDATE
SET storage_policy_id = EXCLUDED.storage_policy_id,
    storage_profile_id = EXCLUDED.storage_profile_id,
    updated_at = now();

-- name: DeleteProjectStorageGroupAssignmentsExcept :execrows
DELETE FROM project_storage_group_assignments
WHERE project_id = @project_id
    AND NOT (storage_group_id = ANY(@keep::uuid[]));

-- name: ListDomainStorageGroupAssignments :many
SELECT domain_id, storage_group_id, storage_policy_id, storage_profile_id, created_at, updated_at
FROM domain_storage_group_assignments
WHERE domain_id = @domain_id
ORDER BY storage_group_id;

-- name: UpsertDomainStorageGroupAssignment :exec
INSERT INTO domain_storage_group_assignments (domain_id, storage_group_id, storage_policy_id, storage_profile_id)
VALUES (@domain_id, @storage_group_id, sqlc.narg(storage_policy_id), sqlc.narg(storage_profile_id))
ON CONFLICT (domain_id, storage_group_id) DO UPDATE
SET storage_policy_id = EXCLUDED.storage_policy_id,
    storage_profile_id = EXCLUDED.storage_profile_id,
    updated_at = now();

-- name: DeleteDomainStorageGroupAssignmentsExcept :execrows
DELETE FROM domain_storage_group_assignments
WHERE domain_id = @domain_id
    AND NOT (storage_group_id = ANY(@keep::uuid[]));

-- name: ListUserStorageGroupAssignmentsOf :many
SELECT user_id, storage_group_id, storage_policy_id, storage_profile_id, created_at, updated_at
FROM user_storage_group_assignments
WHERE user_id = ANY(@ids::uuid[])
ORDER BY user_id, storage_group_id;

-- name: ListProjectStorageGroupAssignmentsOf :many
SELECT project_id, storage_group_id, storage_policy_id, storage_profile_id, created_at, updated_at
FROM project_storage_group_assignments
WHERE project_id = ANY(@ids::uuid[])
ORDER BY project_id, storage_group_id;

-- name: ListDomainStorageGroupAssignmentsOf :many
SELECT domain_id, storage_group_id, storage_policy_id, storage_profile_id, created_at, updated_at
FROM domain_storage_group_assignments
WHERE domain_id = ANY(@ids::uuid[])
ORDER BY domain_id, storage_group_id;
