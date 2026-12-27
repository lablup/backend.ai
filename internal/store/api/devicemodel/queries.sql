-- name: GetDeviceModel :one
SELECT id, vendor, display_name, generation, memory, created_at, updated_at
FROM device_models
WHERE id = @id;
