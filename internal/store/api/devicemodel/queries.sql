-- name: GetDeviceModel :one
SELECT id, vendor, display_name, generation, memory, created_at, updated_at
FROM device_models
WHERE id = @id;

-- name: LockDeviceModel :one
SELECT id, vendor, display_name, generation, memory, created_at, updated_at
FROM device_models
WHERE id = @id
FOR UPDATE;

-- name: UpdateDeviceModel :execrows
UPDATE device_models
SET display_name = COALESCE(sqlc.narg(display_name)::text, display_name),
    vendor = CASE WHEN @clear_vendor::boolean THEN NULL ELSE COALESCE(sqlc.narg(vendor)::text, vendor) END,
    generation = CASE WHEN @clear_generation::boolean THEN NULL ELSE COALESCE(sqlc.narg(generation)::text, generation) END,
    updated_at = now()
WHERE id = @id;

-- name: DeleteDeviceModel :execrows
DELETE FROM device_models WHERE id = @id;

-- name: DeviceModelInUse :one
SELECT EXISTS (SELECT 1 FROM agent_devices a WHERE a.device_model_id = @id)
    OR EXISTS (SELECT 1 FROM kernels k WHERE k.device_model_id = @id);

-- name: KernelWaitsForDevice :one
-- A kernel waits for its allocation when its device model is set, it has not ended and no device
-- of it is recorded.
SELECT EXISTS (
    SELECT 1 FROM kernels k
    WHERE k.device_model_id IN (@target_id, @source_id) AND k.state NOT IN ('terminated', 'cancelled')
        AND NOT EXISTS (SELECT 1 FROM kernel_devices d WHERE d.kernel_id = k.id)
);

-- name: MoveDeviceModelNames :exec
UPDATE device_model_names SET device_model_id = @target_id WHERE device_model_id = @source_id;

-- name: MoveAgentDevices :exec
UPDATE agent_devices SET device_model_id = @target_id, updated_at = now() WHERE device_model_id = @source_id;

-- name: MoveKernels :exec
UPDATE kernels SET device_model_id = @target_id, updated_at = now() WHERE device_model_id = @source_id;

-- name: MoveRecipeDeviceSupports :exec
-- A support of the target in the same place breaks a unique index, which is a Conflict.
UPDATE recipe_device_supports SET device_model_id = @target_id WHERE device_model_id = @source_id;
