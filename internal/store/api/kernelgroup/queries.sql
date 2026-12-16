-- name: GetKernelGroupOwner :one
SELECT session_id
FROM kernel_groups
WHERE id = @id;

-- name: ListEnvironsByID :many
SELECT id, kernel_group_id, key, value
FROM kernel_group_environ
WHERE id = ANY(@ids::uuid[]);

-- name: ListResourceSlotsByID :many
SELECT s.id, s.kernel_group_id, t.slot_name, trim_scale(s.quantity)::text AS quantity
FROM kernel_group_resource_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.id = ANY(@ids::uuid[]);

-- name: ListVFolderMountsByID :many
SELECT id, kernel_group_id, vfolder_id, subpath, mount_destination, mount_perm
FROM kernel_group_vfolder_mounts
WHERE id = ANY(@ids::uuid[]);
