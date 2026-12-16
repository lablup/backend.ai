-- name: CreateSessionProfile :one
INSERT INTO session_profiles (
    name, container_uid, container_main_gid, supplementary_gids, use_sudo, cluster_mode, interpolation_delimiters,
    kernel_image_id, kernel_shared_memory, kernel_environ, kernel_startup_command, kernel_bootstrap_script,
    kernel_batch_timeout_seconds
)
VALUES (
    @name,
    sqlc.narg(container_uid)::integer,
    sqlc.narg(container_main_gid)::integer,
    @supplementary_gids::integer[],
    sqlc.narg(use_sudo)::boolean,
    sqlc.narg(cluster_mode)::varchar,
    sqlc.narg(interpolation_delimiters)::jsonb,
    sqlc.narg(kernel_image_id)::uuid,
    sqlc.narg(kernel_shared_memory)::bigint,
    @kernel_environ::jsonb,
    sqlc.narg(kernel_startup_command)::text,
    sqlc.narg(kernel_bootstrap_script)::text,
    sqlc.narg(kernel_batch_timeout_seconds)::integer
)
RETURNING id;

-- name: GetSessionProfile :one
SELECT id, name, container_uid, container_main_gid, supplementary_gids, use_sudo, cluster_mode,
    interpolation_delimiters, kernel_image_id, kernel_shared_memory, kernel_environ, kernel_startup_command,
    kernel_bootstrap_script, kernel_batch_timeout_seconds, created_at, updated_at
FROM session_profiles
WHERE id = @id;

-- name: LockSessionProfile :one
SELECT id
FROM session_profiles
WHERE id = @id
FOR UPDATE;

-- name: UpdateSessionProfile :one
UPDATE session_profiles
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    container_uid = CASE WHEN @set_container_uid::boolean THEN sqlc.narg(container_uid)::integer ELSE container_uid END,
    container_main_gid = CASE WHEN @set_container_main_gid::boolean THEN sqlc.narg(container_main_gid)::integer ELSE container_main_gid END,
    supplementary_gids = COALESCE(sqlc.narg(supplementary_gids)::integer[], supplementary_gids),
    use_sudo = CASE WHEN @set_use_sudo::boolean THEN sqlc.narg(use_sudo)::boolean ELSE use_sudo END,
    cluster_mode = CASE WHEN @set_cluster_mode::boolean THEN sqlc.narg(cluster_mode)::varchar ELSE cluster_mode END,
    interpolation_delimiters = CASE WHEN @set_interpolation_delimiters::boolean THEN sqlc.narg(interpolation_delimiters)::jsonb ELSE interpolation_delimiters END,
    kernel_image_id = CASE WHEN @set_kernel_image_id::boolean THEN sqlc.narg(kernel_image_id)::uuid ELSE kernel_image_id END,
    kernel_shared_memory = CASE WHEN @set_kernel_shared_memory::boolean THEN sqlc.narg(kernel_shared_memory)::bigint ELSE kernel_shared_memory END,
    kernel_environ = COALESCE(sqlc.narg(kernel_environ)::jsonb, kernel_environ),
    kernel_startup_command = CASE WHEN @set_kernel_startup_command::boolean THEN sqlc.narg(kernel_startup_command)::text ELSE kernel_startup_command END,
    kernel_bootstrap_script = CASE WHEN @set_kernel_bootstrap_script::boolean THEN sqlc.narg(kernel_bootstrap_script)::text ELSE kernel_bootstrap_script END,
    kernel_batch_timeout_seconds = CASE WHEN @set_kernel_batch_timeout_seconds::boolean THEN sqlc.narg(kernel_batch_timeout_seconds)::integer ELSE kernel_batch_timeout_seconds END,
    updated_at = now()
WHERE id = @id
RETURNING id;

-- name: DeleteSessionProfile :execrows
DELETE FROM session_profiles
WHERE id = @id;

-- name: SessionProfileInUse :one
SELECT EXISTS (SELECT 1 FROM users t WHERE t.session_profile_id = @id)
    OR EXISTS (SELECT 1 FROM projects t WHERE t.session_profile_id = @id)
    OR EXISTS (SELECT 1 FROM domains t WHERE t.session_profile_id = @id)
    OR EXISTS (SELECT 1 FROM resource_groups t WHERE t.session_profile_id = @id)
    OR EXISTS (SELECT 1 FROM user_resource_group_assignments t WHERE t.session_profile_id = @id)
    OR EXISTS (SELECT 1 FROM project_resource_group_assignments t WHERE t.session_profile_id = @id)
    OR EXISTS (SELECT 1 FROM domain_resource_group_assignments t WHERE t.session_profile_id = @id);

-- name: ImageExists :one
SELECT EXISTS (SELECT 1 FROM images WHERE id = @id);

-- name: ExistingVFolderIDs :many
SELECT id
FROM vfolders
WHERE id = ANY(@ids::uuid[]);

-- name: ExistingSlotNames :many
SELECT slot_name
FROM resource_slot_types
WHERE slot_name = ANY(@names::varchar[]);

-- name: ListSessionProfileSlots :many
SELECT k.session_profile_id, t.slot_name, k.quantity::text AS quantity
FROM session_profile_kernel_slots k
JOIN resource_slot_types t ON t.id = k.resource_slot_type_id
WHERE k.session_profile_id = ANY(@ids::uuid[])
ORDER BY k.session_profile_id, t.rank, t.slot_name;

-- name: ListSessionProfileMounts :many
SELECT session_profile_id, vfolder_id, mount_destination, subpath, mount_permission
FROM session_profile_mounts
WHERE session_profile_id = ANY(@ids::uuid[])
ORDER BY session_profile_id, id;

-- name: DeleteSessionProfileSlots :exec
DELETE FROM session_profile_kernel_slots
WHERE session_profile_id = @id;

-- name: InsertSessionProfileSlots :execrows
INSERT INTO session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
SELECT @id::uuid, t.id, q.quantity::numeric
FROM unnest(@slot_names::varchar[]) WITH ORDINALITY AS n(slot_name, pos)
JOIN unnest(@quantities::text[]) WITH ORDINALITY AS q(quantity, pos) ON q.pos = n.pos
JOIN resource_slot_types t ON t.slot_name = n.slot_name;

-- name: DeleteSessionProfileMounts :exec
DELETE FROM session_profile_mounts
WHERE session_profile_id = @id;

-- name: InsertSessionProfileMounts :exec
INSERT INTO session_profile_mounts (session_profile_id, vfolder_id, mount_destination, subpath, mount_permission)
SELECT @id::uuid, v.vfolder_id, NULLIF(d.mount_destination, ''), NULLIF(s.subpath, ''), NULLIF(p.mount_permission, '')
FROM unnest(@vfolder_ids::uuid[]) WITH ORDINALITY AS v(vfolder_id, pos)
JOIN unnest(@mount_destinations::text[]) WITH ORDINALITY AS d(mount_destination, pos) ON d.pos = v.pos
JOIN unnest(@subpaths::text[]) WITH ORDINALITY AS s(subpath, pos) ON s.pos = v.pos
JOIN unnest(@mount_permissions::text[]) WITH ORDINALITY AS p(mount_permission, pos) ON p.pos = v.pos;
