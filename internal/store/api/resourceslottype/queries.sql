-- name: CreateResourceSlotType :one
INSERT INTO resource_slot_types (
    slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon,
    number_format_binary, number_format_round_length, rank
)
VALUES (
    @slot_name, @slot_type,
    COALESCE(sqlc.narg(required)::boolean, false),
    COALESCE(sqlc.narg(enabled)::boolean, true),
    COALESCE(sqlc.narg(display_name)::varchar, ''),
    COALESCE(sqlc.narg(description)::varchar, ''),
    COALESCE(sqlc.narg(display_unit)::varchar, ''),
    COALESCE(sqlc.narg(display_icon)::varchar, ''),
    COALESCE(sqlc.narg(number_format_binary)::boolean, false),
    COALESCE(sqlc.narg(number_format_round_length)::integer, 0),
    COALESCE(sqlc.narg(rank)::integer, 0)
)
RETURNING id, slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon,
    number_format_binary, number_format_round_length, rank, created_at, updated_at;

-- name: GetResourceSlotType :one
SELECT id, slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon,
    number_format_binary, number_format_round_length, rank, created_at, updated_at
FROM resource_slot_types
WHERE id = @id;

-- name: LockResourceSlotType :one
SELECT id, slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon,
    number_format_binary, number_format_round_length, rank, created_at, updated_at
FROM resource_slot_types
WHERE id = @id
FOR UPDATE;

-- name: UpdateResourceSlotType :one
UPDATE resource_slot_types
SET required = COALESCE(sqlc.narg(required)::boolean, required),
    enabled = COALESCE(sqlc.narg(enabled)::boolean, enabled),
    display_name = COALESCE(sqlc.narg(display_name)::varchar, display_name),
    description = COALESCE(sqlc.narg(description)::varchar, description),
    display_unit = COALESCE(sqlc.narg(display_unit)::varchar, display_unit),
    display_icon = COALESCE(sqlc.narg(display_icon)::varchar, display_icon),
    number_format_binary = COALESCE(sqlc.narg(number_format_binary)::boolean, number_format_binary),
    number_format_round_length = COALESCE(sqlc.narg(number_format_round_length)::integer, number_format_round_length),
    rank = COALESCE(sqlc.narg(rank)::integer, rank),
    updated_at = now()
WHERE id = @id
RETURNING id, slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon,
    number_format_binary, number_format_round_length, rank, created_at, updated_at;

-- name: PurgeResourceSlotType :execrows
DELETE FROM resource_slot_types
WHERE id = @id;

-- name: ResourceSlotTypeInUse :one
SELECT EXISTS (SELECT 1 FROM agent_resources x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM kernel_group_resource_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM resource_allocations x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM session_template_kernel_group_resource_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM image_resource_limits x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM scheduling_profile_fair_share_weights x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM session_profile_kernel_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM resource_preset_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM domain_fair_share_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM project_fair_share_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM user_fair_share_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM domain_usage_bucket_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM project_usage_bucket_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM user_usage_bucket_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM kernel_usage_record_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM resource_policy_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM deployment_revision_preset_resource_slots x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM model_card_resource_requirements x WHERE x.resource_slot_type_id = @id)
    OR EXISTS (SELECT 1 FROM deployment_revision_resource_slots x WHERE x.resource_slot_type_id = @id);
