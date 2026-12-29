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

-- name: LockIngressCluster :one
-- The lock of a create. It blocks an update and a purge of the execution environment.
SELECT kind, namespace
FROM execution_environments
WHERE id = @id
FOR SHARE;
