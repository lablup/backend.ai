-- name: GetDeviceModel :one
SELECT id, vendor, display_name, generation, memory, created_at, updated_at
FROM device_models
WHERE id = @id;

-- name: ListDeviceModelsByID :many
SELECT id, vendor, display_name, generation, memory, created_at, updated_at
FROM device_models
WHERE id = ANY(@ids::uuid[]);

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
    OR EXISTS (SELECT 1 FROM kernels k WHERE k.device_model_id = @id)
    OR EXISTS (SELECT 1 FROM kernel_groups g WHERE g.device_model_id = @id)
    OR EXISTS (SELECT 1 FROM deployment_revisions v WHERE v.device_model_id = @id)
    OR EXISTS (SELECT 1 FROM model_revisions m WHERE m.device_model_id = @id)
    OR EXISTS (SELECT 1 FROM device_models d
        JOIN deployment_group_components c ON c.state = 'waiting'
            AND (c.spec -> 'Revision' ->> 'DeviceModelID' = d.id::text
                OR c.spec -> 'ModelRevision' ->> 'DeviceModelID' = d.id::text)
        WHERE d.id = @id);

-- name: WaitingComponentsOfDeviceModel :many
-- The components with no deployment yet whose stored values name the device model. Only a
-- waiting component is made later.
SELECT c.id, c.spec
FROM device_models d
JOIN deployment_group_components c ON c.state = 'waiting'
    AND (c.spec -> 'Revision' ->> 'DeviceModelID' = d.id::text
        OR c.spec -> 'ModelRevision' ->> 'DeviceModelID' = d.id::text)
WHERE d.id = @id
ORDER BY c.id;

-- name: SetComponentSpec :exec
UPDATE deployment_group_components SET spec = @spec::jsonb WHERE id = @id;

-- name: SubjectWaitsForDevice :one
-- A kernel waits for its allocation when its device model is set, it has not ended and no device
-- of it is recorded. A replica without a session waits the same way for the device model of its
-- revision.
SELECT (EXISTS (
    SELECT 1 FROM kernels k
    WHERE k.device_model_id IN (@target_id, @source_id) AND k.state NOT IN ('terminated', 'cancelled')
        AND NOT EXISTS (SELECT 1 FROM kernel_devices d WHERE d.kernel_id = k.id)
) OR EXISTS (
    SELECT 1 FROM deployment_revisions v
    JOIN replicas r ON r.revision_id = v.id
    WHERE v.device_model_id IN (@target_id, @source_id) AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'
        AND NOT EXISTS (SELECT 1 FROM kernel_devices d WHERE d.replica_id = r.id)
))::boolean AS waits;

-- name: MoveDeviceModelNames :exec
UPDATE device_model_names SET device_model_id = @target_id WHERE device_model_id = @source_id;

-- name: MoveAgentDevices :exec
UPDATE agent_devices SET device_model_id = @target_id, updated_at = now() WHERE device_model_id = @source_id;

-- name: MoveKernels :exec
UPDATE kernels SET device_model_id = @target_id, updated_at = now() WHERE device_model_id = @source_id;

-- name: MoveKernelGroups :exec
UPDATE kernel_groups SET device_model_id = @target_id WHERE device_model_id = @source_id;

-- name: MoveDeploymentRevisions :exec
UPDATE deployment_revisions SET device_model_id = @target_id WHERE device_model_id = @source_id;

-- name: MoveModelRevisions :exec
UPDATE model_revisions SET device_model_id = @target_id WHERE device_model_id = @source_id;

-- name: DeleteOverlappingRecipeDeviceSupports :exec
-- Run before MoveRecipeDeviceSupports, on the supports of the two device models, which meet in
-- one revision. A configuration with a named condition assigns a device; the support of a
-- generic configuration only holds a mark. An assignment wins over "unsupported" and over a
-- mark, "unsupported" wins over a mark, and between two alike the support of the target stays.
DELETE FROM recipe_device_supports d
WHERE d.device_model_id IN (@source_id, @target_id) AND (
    (d.configuration_id IS NULL AND (
        EXISTS (SELECT 1 FROM recipe_device_supports a
            JOIN recipe_configurations c ON c.id = a.configuration_id AND c.device_condition = 'named'
            WHERE a.revision_id = d.revision_id AND a.device_model_id IN (@source_id, @target_id))
        OR (d.device_model_id = @source_id AND EXISTS (SELECT 1 FROM recipe_device_supports u
            WHERE u.revision_id = d.revision_id AND u.device_model_id = @target_id AND u.configuration_id IS NULL))))
    OR EXISTS (SELECT 1 FROM recipe_configurations g
        WHERE g.id = d.configuration_id AND g.device_condition = 'generic' AND EXISTS (
            SELECT 1 FROM recipe_device_supports o
            LEFT JOIN recipe_configurations c ON c.id = o.configuration_id
            WHERE o.revision_id = d.revision_id AND o.device_model_id IN (@source_id, @target_id)
                AND (o.configuration_id IS NULL OR c.device_condition = 'named')))
    OR (d.device_model_id = @source_id AND EXISTS (SELECT 1 FROM recipe_device_supports t
        WHERE t.device_model_id = @target_id AND t.configuration_id = d.configuration_id)));

-- name: MoveRecipeDeviceSupports :exec
UPDATE recipe_device_supports SET device_model_id = @target_id WHERE device_model_id = @source_id;
