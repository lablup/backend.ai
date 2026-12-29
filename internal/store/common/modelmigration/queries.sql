-- A model deployment that is not migrated is a deployment with no owner and no model_deployments
-- row that has a revision with a model column: a runtime variant, a model folder or a model
-- definition (BEP-1104).

-- name: IsUnmigrated :one
SELECT EXISTS (
    SELECT 1 FROM deployments d
    WHERE d.id = @id::uuid AND d.managed_by IS NULL
        AND NOT EXISTS (SELECT 1 FROM model_deployments m WHERE m.id = d.id)
        AND EXISTS (
            SELECT 1 FROM deployment_revisions v
            WHERE v.deployment_id = d.id
                AND (v.runtime_variant_id IS NOT NULL OR v.model_vfolder_id IS NOT NULL OR v.model_definition IS NOT NULL))
) AS found;

-- name: ListUnmigrated :many
SELECT d.id::uuid AS id
FROM deployments d
WHERE d.id > @after::uuid AND d.managed_by IS NULL
    AND NOT EXISTS (SELECT 1 FROM model_deployments m WHERE m.id = d.id)
    AND EXISTS (
        SELECT 1 FROM deployment_revisions v
        WHERE v.deployment_id = d.id
            AND (v.runtime_variant_id IS NOT NULL OR v.model_vfolder_id IS NOT NULL OR v.model_definition IS NOT NULL))
ORDER BY d.id
LIMIT @lim;

-- name: LockDeployment :many
-- The lock keeps the revisions from changing: an added revision takes it too.
SELECT d.id::uuid AS id
FROM deployments d
WHERE d.id = @id::uuid
FOR UPDATE;

-- name: LockShares :many
-- Taken after the lock of the deployment and before the graph is read: an answer or a withdrawal
-- of a share that is under way commits first, and a later one reads the moved share.
SELECT id FROM entity_shares
WHERE target_entity_type = 'deployment' AND target_entity_id = @id::uuid
ORDER BY id
FOR UPDATE;

-- name: InsertModelDeployment :exec
INSERT INTO model_deployments (id, created_at)
SELECT d.id, d.created_at FROM deployments d WHERE d.id = @id::uuid;

-- name: InsertModelRevisions :exec
-- One model revision for each revision, with its number and its creation time. A revision of main
-- keeps the complete definition in model_definition; a model revision has the one column and
-- marks such a definition resolved.
INSERT INTO model_revisions (model_deployment_id, revision_number, deployment_revision_id, image_id, cluster_mode, cluster_size,
    resource_opts, environ, model_vfolder_id, model_mount_destination, model_mount_subpath, model_mount_permission,
    runtime_variant_id, model_definition_path, model_definition_override, model_definition_resolved, revision_preset_id,
    device_model_id, recipe_revision_id, recipe_configuration_id, recipe_changed_fields, cuda_devices, created_at)
SELECT v.deployment_id, v.revision_number, v.id, v.image_id, v.cluster_mode, v.cluster_size,
    v.resource_opts, v.environ, v.model_vfolder_id, v.model_mount_destination, v.model_mount_subpath, v.model_mount_permission,
    v.runtime_variant_id, v.model_definition_path, COALESCE(v.model_definition_override, v.model_definition),
    v.model_definition_override IS NULL AND COALESCE(jsonb_typeof(v.model_definition) <> 'null', false),
    v.revision_preset_id, v.device_model_id, v.recipe_revision_id, v.recipe_configuration_id, v.recipe_changed_fields, v.cuda_devices, v.created_at
FROM deployment_revisions v
WHERE v.deployment_id = @id::uuid;

-- name: InsertModelRevisionSlots :exec
INSERT INTO model_revision_resource_slots (model_revision_id, resource_slot_type_id, quantity)
SELECT r.id, s.resource_slot_type_id, s.quantity
FROM deployment_revision_resource_slots s
JOIN model_revisions r ON r.deployment_revision_id = s.deployment_revision_id
WHERE r.model_deployment_id = @id::uuid;

-- name: InsertModelRevisionMounts :exec
-- The id is kept: it gives the order of the mounts.
INSERT INTO model_revision_mounts (id, model_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
SELECT m.id, r.id, m.vfolder_id, m.mount_destination, m.mount_permission, m.subpath
FROM deployment_revision_mounts m
JOIN model_revisions r ON r.deployment_revision_id = m.deployment_revision_id
WHERE r.model_deployment_id = @id::uuid;

-- name: InsertModelRevisionPresetValues :exec
INSERT INTO model_revision_preset_values (id, model_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
SELECT p.id, r.id, p.runtime_variant_preset_id, p.preset_target, p.value_type, p.key, p.value
FROM deployment_revision_runtime_variant_preset_values p
JOIN model_revisions r ON r.deployment_revision_id = p.deployment_revision_id
WHERE r.model_deployment_id = @id::uuid;

-- name: SetManagedByModelDeployment :exec
UPDATE deployments SET managed_by = 'model_deployment' WHERE id = @id::uuid;

-- name: MoveShares :exec
-- Every share of the deployment, whatever its status, is addressed to the model deployment from
-- now on. It keeps its id.
UPDATE entity_shares SET target_entity_type = 'model_deployment'
WHERE target_entity_type = 'deployment' AND target_entity_id = @id::uuid;
