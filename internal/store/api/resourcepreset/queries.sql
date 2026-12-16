-- name: CreateResourcePreset :one
INSERT INTO resource_presets (name, shared_memory, resource_group_id)
VALUES (@name, sqlc.narg(shared_memory), sqlc.narg(resource_group_id))
RETURNING id, name, shared_memory, resource_group_id, created_at, updated_at;

-- name: GetResourcePreset :one
SELECT id, name, shared_memory, resource_group_id, created_at, updated_at
FROM resource_presets
WHERE id = @id;

-- name: LockResourcePreset :one
SELECT id, name, shared_memory, resource_group_id, created_at, updated_at
FROM resource_presets
WHERE id = @id
FOR UPDATE;

-- name: UpdateResourcePreset :one
UPDATE resource_presets
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    shared_memory = CASE
        WHEN @clear_shared_memory::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(shared_memory)::bigint, shared_memory)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, name, shared_memory, resource_group_id, created_at, updated_at;

-- name: MoveResourcePreset :one
UPDATE resource_presets
SET resource_group_id = sqlc.narg(resource_group_id),
    updated_at = now()
WHERE id = @id
RETURNING id, name, shared_memory, resource_group_id, created_at, updated_at;

-- name: DeleteResourcePreset :execrows
DELETE FROM resource_presets
WHERE id = @id;

-- name: ListPresetSlots :many
SELECT s.resource_preset_id, t.slot_name, trim_scale(s.quantity)::text AS quantity
FROM resource_preset_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.resource_preset_id = ANY(@preset_ids::uuid[])
ORDER BY s.resource_preset_id, t.rank, t.slot_name;

-- name: DeletePresetSlots :exec
DELETE FROM resource_preset_slots
WHERE resource_preset_id = @resource_preset_id;

-- name: InsertPresetSlots :execrows
-- slots is a JSON array of objects with slot_name and quantity, the quantity as text.
INSERT INTO resource_preset_slots (resource_preset_id, resource_slot_type_id, quantity)
SELECT @resource_preset_id::uuid, t.id, u.quantity::numeric
FROM jsonb_to_recordset(@slots::jsonb) AS u(slot_name text, quantity text)
JOIN resource_slot_types t ON t.slot_name = u.slot_name;

-- name: UnknownSlotNames :many
SELECT n::text AS slot_name
FROM unnest(@names::text[]) AS n
WHERE NOT EXISTS (SELECT 1 FROM resource_slot_types t WHERE t.slot_name = n)
ORDER BY n;

-- name: ExistingResourceGroups :many
SELECT id FROM resource_groups WHERE id = ANY(@ids::uuid[]);
