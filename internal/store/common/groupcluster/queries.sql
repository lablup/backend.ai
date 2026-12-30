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

-- name: LockClusterGroups :many
-- The groups of the cluster, locked in the order of their ids. A claim of an address of one holds
-- it FOR SHARE; the foreign key check of a new row that names one is not blocked.
SELECT id
FROM resource_groups
WHERE execution_environment_id = @execution_environment_id
ORDER BY id
FOR NO KEY UPDATE;

-- name: GroupsHaveIngressFrontends :one
-- Whether a deployment or a session of the groups has an ingress frontend, a releasing one
-- included.
SELECT EXISTS (
    SELECT 1
    FROM deployments d
    JOIN ingress_backends b ON b.entity_type = 'deployment' AND b.entity_id = d.id
    JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
    WHERE d.resource_group_id = ANY(@group_ids::uuid[])
    UNION ALL
    SELECT 1
    FROM sessions s
    JOIN ingress_backends b ON b.entity_type = 'session' AND b.entity_id = s.id
    JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
    WHERE s.resource_group_id = ANY(@group_ids::uuid[])
) AS found;
