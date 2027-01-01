-- name: GetProjectProfile :one
SELECT p.session_profile_id
FROM projects p
WHERE p.id = @id;

-- name: GetUserProfile :one
-- The profile of the user and the account of the user, which the personal values are made of.
SELECT u.session_profile_id, u.container_uid, u.container_main_gid, u.container_gids
FROM users u
WHERE u.id = @id;

-- name: GetDomainProfile :one
SELECT d.session_profile_id
FROM domains d
WHERE d.id = @id;

-- name: GetResourceGroupProfile :one
SELECT rg.session_profile_id
FROM resource_groups rg
WHERE rg.id = @id;

-- name: GetProjectAssignment :one
SELECT session_profile_id, resource_policy_id
FROM project_resource_group_assignments
WHERE project_id = @project_id AND resource_group_id = @resource_group_id;

-- name: GetUserAssignment :one
SELECT session_profile_id, resource_policy_id
FROM user_resource_group_assignments
WHERE user_id = @user_id AND resource_group_id = @resource_group_id;

-- name: GetDomainAssignment :one
SELECT session_profile_id, resource_policy_id
FROM domain_resource_group_assignments
WHERE domain_id = @domain_id AND resource_group_id = @resource_group_id;

-- name: GetSessionProfile :one
SELECT id, container_uid, container_main_gid, use_sudo, cluster_mode, interpolation_delimiters,
    kernel_image_id, supplementary_gids, kernel_environ, kernel_shared_memory, kernel_startup_command, kernel_bootstrap_script, kernel_batch_timeout_seconds
FROM session_profiles
WHERE id = @id;

-- name: ListSessionProfileSlots :many
SELECT t.slot_name, p.quantity::text AS quantity
FROM session_profile_kernel_slots p
JOIN resource_slot_types t ON t.id = p.resource_slot_type_id
WHERE p.session_profile_id = @session_profile_id
ORDER BY t.slot_name;

-- name: ListSessionProfileMounts :many
SELECT vfolder_id, subpath, mount_destination, mount_permission
FROM session_profile_mounts
WHERE session_profile_id = @session_profile_id
ORDER BY id;
