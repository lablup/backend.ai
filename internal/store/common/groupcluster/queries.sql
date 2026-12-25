-- name: LockGroupCluster :one
SELECT execution_environment_id
FROM resource_groups
WHERE id = @id
FOR UPDATE;

-- name: LockClusterNodeLabelKey :one
SELECT node_label_key
FROM execution_environments
WHERE id = @id
FOR NO KEY UPDATE;

-- name: ClusterHasOtherGroup :one
SELECT EXISTS (SELECT 1 FROM resource_groups WHERE execution_environment_id = @execution_environment_id AND id <> @resource_group_id);

-- name: SetGroupCluster :exec
UPDATE resource_groups
SET execution_environment_id = @execution_environment_id
WHERE id = @id;

-- name: DeleteGroupLabelValues :exec
DELETE FROM resource_group_node_label_values
WHERE resource_group_id = @resource_group_id;

-- name: InsertGroupLabelValues :exec
INSERT INTO resource_group_node_label_values (resource_group_id, execution_environment_id, value, position)
SELECT @resource_group_id, @execution_environment_id, v.value, v.position
FROM unnest(@label_values::text[]) WITH ORDINALITY AS v (value, position);

-- name: DeleteGroupClusterLabelValues :exec
DELETE FROM resource_group_node_label_values
WHERE resource_group_id = @resource_group_id AND execution_environment_id = @execution_environment_id;

-- name: ClearGroupCluster :exec
UPDATE resource_groups
SET execution_environment_id = NULL
WHERE id = @id AND execution_environment_id = @execution_environment_id;

-- name: DeleteClusterLabelValues :exec
DELETE FROM resource_group_node_label_values
WHERE execution_environment_id = @execution_environment_id;

-- name: ClearClusterOfGroups :exec
UPDATE resource_groups
SET execution_environment_id = NULL
WHERE execution_environment_id = @execution_environment_id;
