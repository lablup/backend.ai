-- name: CreateIngressGateway :one
INSERT INTO ingress_gateways (ingress_gateway_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name)
VALUES (@ingress_gateway_group_id, @execution_environment_id, @kind, @settings, sqlc.narg(gateway_namespace), sqlc.narg(gateway_name))
RETURNING id, ingress_gateway_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at;

-- name: GetIngressGateway :one
SELECT id, ingress_gateway_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at
FROM ingress_gateways
WHERE id = @id;

-- name: GetIngressGateways :many
SELECT id, ingress_gateway_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at
FROM ingress_gateways
WHERE id = ANY(@ids::uuid[]);

-- name: GetIngressGatewayAuths :many
-- The settings of the Gateway of each authenticated ingress gateway. They are of the ingress gateway only in the
-- row of the Gateway it has now that names it: with no such row they are pending.
SELECT i.id, COALESCE(r.state, 'pending')::text AS state, COALESCE(r.failure_reason, '')::text AS failure_reason
FROM ingress_gateways i
JOIN ingress_gateway_groups g ON g.id = i.ingress_gateway_group_id
LEFT JOIN ingress_gateway_auths r ON r.execution_environment_id = i.execution_environment_id
    AND r.gateway_namespace = i.gateway_namespace AND r.gateway_name = i.gateway_name AND r.ingress_gateway_id = i.id
WHERE i.id = ANY(@ids::uuid[]) AND g.purpose = 'authenticated' AND i.gateway_name IS NOT NULL;

-- name: LockIngressGatewayCluster :one
-- The lock of a create and of an update. It blocks an update and a purge of the execution environment.
SELECT kind, namespace
FROM execution_environments
WHERE id = @id
FOR SHARE;

-- A create locks the execution environment, then the ingress gateway group, then the ingress frontends. An update
-- locks the group, the environment, the ingress gateway, then the frontends; its group lock is shared, so no claim
-- waits for it.

-- name: LockIngressGatewayGroupOfWrite :exec
-- The lock of an update. It blocks an update and a purge of the ingress gateway group.
SELECT id
FROM ingress_gateway_groups
WHERE id = @id
FOR SHARE;

-- name: LockIngressGatewayGroupAgainstClaims :exec
-- The lock of a create and of a purge. It also blocks a claim of an address in the group, which
-- locks the group FOR SHARE: no ingress frontend is added between the check of a purge and its
-- delete, and a create adds to its scope every ingress that uses the group.
SELECT id
FROM ingress_gateway_groups
WHERE id = @id
FOR NO KEY UPDATE;

-- name: LockIngressGateway :one
SELECT id, ingress_gateway_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at
FROM ingress_gateways
WHERE id = @id
FOR UPDATE;

-- name: UpdateIngressGateway :one
-- No row when the ingress gateway holds the values already.
UPDATE ingress_gateways
SET kind = @kind,
    settings = @settings,
    gateway_namespace = sqlc.narg(gateway_namespace),
    gateway_name = sqlc.narg(gateway_name),
    updated_at = now()
WHERE id = @id
  AND (kind, settings, gateway_namespace, gateway_name)
      IS DISTINCT FROM (@kind, @settings, sqlc.narg(gateway_namespace), sqlc.narg(gateway_name))
RETURNING id, ingress_gateway_group_id, execution_environment_id, kind, settings, gateway_namespace, gateway_name, created_at, updated_at;

-- name: DeleteIngressGateway :execrows
DELETE FROM ingress_gateways
WHERE id = @id;

-- name: PendIngressFrontends :exec
-- The frontends of the group, by their current or previous address, whose target has a resource
-- group of the execution environment wait for the worker again. A releasing one stays.
-- The rows are locked in the order of their ids, as every write of several frontends locks them.
WITH locked AS MATERIALIZED (
    SELECT f.id
    FROM ingress_frontends f
    WHERE f.state <> 'releasing'
      AND (f.ingress_gateway_group_id = @ingress_gateway_group_id OR f.previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid)
      AND EXISTS (
          SELECT 1
          FROM ingress_backends b
          WHERE b.ingress_id = f.ingress_id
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

-- name: IngressGatewayHasFrontends :one
-- Whether a frontend of the group, in any state and by its current or previous address, has a
-- target whose resource group is of the execution environment.
SELECT EXISTS (
    SELECT 1
    FROM ingress_frontends f
    JOIN ingress_backends b ON b.ingress_id = f.ingress_id
    WHERE (f.ingress_gateway_group_id = @ingress_gateway_group_id OR f.previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid)
      AND (EXISTS (
              SELECT 1 FROM sessions s
              JOIN resource_groups g ON g.id = s.resource_group_id
              WHERE b.entity_type = 'session' AND s.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)
        OR EXISTS (
              SELECT 1 FROM deployments d
              JOIN resource_groups g ON g.id = d.resource_group_id
              WHERE b.entity_type = 'deployment' AND d.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)));

-- name: ListIngressesOfNewIngressGateway :many
-- The ingresses an ingress gateway of the group in the execution environment takes into its scope,
-- by the rule of ingressclaim (ListClaimGatewayChanges): a frontend of the group, a releasing one
-- included, or a previous address of it while the frontend has a url, on a target whose resource
-- group is of the execution environment.
SELECT DISTINCT f.ingress_id::uuid AS id
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
WHERE (f.ingress_gateway_group_id = @ingress_gateway_group_id
        OR (f.previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND f.url IS NOT NULL))
  AND (EXISTS (
          SELECT 1 FROM sessions s
          JOIN resource_groups g ON g.id = s.resource_group_id
          WHERE b.entity_type = 'session' AND s.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid)
    OR EXISTS (
          SELECT 1 FROM deployments d
          JOIN resource_groups g ON g.id = d.resource_group_id
          WHERE b.entity_type = 'deployment' AND d.id = b.entity_id AND g.execution_environment_id = @execution_environment_id::uuid));
