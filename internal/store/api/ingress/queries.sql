-- name: CreateIngress :one
INSERT INTO ingresses (ingress_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name)
VALUES (@ingress_group_id, @execution_environment_id, @kind, @settings, sqlc.narg(gateway_namespace), sqlc.narg(gateway_name))
RETURNING id, ingress_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at;

-- name: GetIngress :one
SELECT id, ingress_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at
FROM ingresses
WHERE id = @id;

-- name: GetIngresses :many
SELECT id, ingress_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at
FROM ingresses
WHERE id = ANY(@ids::uuid[]);

-- name: GetIngressAuths :many
-- The settings of the Gateway of each authenticated ingress. They are of the ingress only in the
-- row of the Gateway it has now that names it: with no such row they are pending.
SELECT i.id, COALESCE(r.state, 'pending')::text AS state, COALESCE(r.failure_reason, '')::text AS failure_reason
FROM ingresses i
JOIN ingress_groups g ON g.id = i.ingress_group_id
LEFT JOIN ingress_gateway_auths r ON r.execution_environment_id = i.execution_environment_id
    AND r.gateway_namespace = i.gateway_namespace AND r.gateway_name = i.gateway_name AND r.ingress_id = i.id
WHERE i.id = ANY(@ids::uuid[]) AND g.purpose = 'authenticated' AND i.gateway_name IS NOT NULL;

-- name: LockIngressCluster :one
-- The lock of a create and of an update. It blocks an update and a purge of the execution environment.
SELECT kind, namespace
FROM execution_environments
WHERE id = @id
FOR SHARE;

-- The lock order of the ingress writes is the ingress group, then the execution environment, then
-- the ingress, then the ingress frontends.

-- name: LockIngressGroupOfWrite :exec
-- The lock of a create and of an update. It blocks an update and a purge of the ingress group.
SELECT id
FROM ingress_groups
WHERE id = @id
FOR SHARE;

-- name: LockIngressGroupOfPurge :exec
-- It also blocks a claim of an address in the group, which locks the group FOR SHARE, so no
-- ingress frontend is added between the check and the delete.
SELECT id
FROM ingress_groups
WHERE id = @id
FOR NO KEY UPDATE;

-- name: LockIngress :one
SELECT id, ingress_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at
FROM ingresses
WHERE id = @id
FOR UPDATE;

-- name: UpdateIngress :one
-- No row when the ingress holds the values already.
UPDATE ingresses
SET kind = @kind,
    settings = @settings,
    gateway_namespace = sqlc.narg(gateway_namespace),
    gateway_name = sqlc.narg(gateway_name),
    updated_at = now()
WHERE id = @id
  AND (kind, settings, gateway_namespace, gateway_name)
      IS DISTINCT FROM (@kind, @settings, sqlc.narg(gateway_namespace), sqlc.narg(gateway_name))
RETURNING id, ingress_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at;

-- name: DeleteIngress :execrows
DELETE FROM ingresses
WHERE id = @id;

-- name: PendIngressFrontends :exec
-- The frontends of the group, by their current or previous address, whose target has a resource
-- group of the execution environment wait for the worker again. A releasing one stays.
-- The rows are locked in the order of their ids, as every write of several frontends locks them.
WITH locked AS MATERIALIZED (
    SELECT f.id
    FROM ingress_frontends f
    WHERE f.state <> 'releasing'
      AND (f.ingress_group_id = @ingress_group_id OR f.previous_ingress_group_id = @ingress_group_id::uuid)
      AND EXISTS (
          SELECT 1
          FROM ingress_backends b
          WHERE b.id = f.ingress_backend_id
            AND (EXISTS (
                    SELECT 1 FROM sessions s
                    JOIN resource_groups g ON g.id = s.resource_group_id
                    WHERE b.entity_type = 'session' AND s.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)
              OR EXISTS (
                    SELECT 1 FROM deployments d
                    JOIN resource_groups g ON g.id = d.resource_group_id
                    WHERE b.entity_type = 'deployment' AND d.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)))
    ORDER BY f.id
    FOR NO KEY UPDATE OF f)
UPDATE ingress_frontends
SET state = 'pending',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id IN (SELECT id FROM locked);

-- name: IngressHasFrontends :one
-- Whether a frontend of the group, in any state and by its current or previous address, has a
-- target whose resource group is of the execution environment.
SELECT EXISTS (
    SELECT 1
    FROM ingress_frontends f
    JOIN ingress_backends b ON b.id = f.ingress_backend_id
    WHERE (f.ingress_group_id = @ingress_group_id OR f.previous_ingress_group_id = @ingress_group_id::uuid)
      AND (EXISTS (
              SELECT 1 FROM sessions s
              JOIN resource_groups g ON g.id = s.resource_group_id
              WHERE b.entity_type = 'session' AND s.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)
        OR EXISTS (
              SELECT 1 FROM deployments d
              JOIN resource_groups g ON g.id = d.resource_group_id
              WHERE b.entity_type = 'deployment' AND d.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)));
