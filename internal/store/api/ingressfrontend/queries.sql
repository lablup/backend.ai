-- name: GetIngressFrontendTarget :one
SELECT f.ingress_id, b.entity_type, b.entity_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
WHERE f.id = @id;

-- name: ListIngressFrontendsByID :many
-- The gateway_ columns are the ingress gateway the frontend uses, chosen as the worker does
-- (AddressSource of store/common/ingressaddress); gateway_kind is empty with none. The previous_
-- columns are the previous address while it is open, that of a frontend with a url;
-- previous_group_name is empty with none.
SELECT f.id, f.ingress_id, f.ingress_gateway_group_id, g.name AS group_name, g.purpose, g.network,
       b.entity_type, b.entity_id, b.app_name, b.port AS target_port,
       f.subdomain, f.port, f.url, f.state, f.failure_reason, f.changed_at, f.created_at, f.updated_at,
       COALESCE(i.id, '00000000-0000-0000-0000-000000000000')::uuid AS gateway_id,
       COALESCE(i.kind, '')::text AS gateway_kind,
       COALESCE(i.execution_environment_id, '00000000-0000-0000-0000-000000000000')::uuid AS gateway_environment_id,
       COALESCE(pg.id, '00000000-0000-0000-0000-000000000000')::uuid AS previous_group_id,
       COALESCE(pg.name, '')::text AS previous_group_name, COALESCE(pg.purpose, '')::text AS previous_purpose,
       COALESCE(f.previous_subdomain, '')::text AS previous_subdomain, COALESCE(f.previous_port, 0)::integer AS previous_port
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
LEFT JOIN deployments d ON b.entity_type = 'deployment' AND d.id = b.entity_id
LEFT JOIN sessions s ON b.entity_type = 'session' AND s.id = b.entity_id
LEFT JOIN resource_groups rg ON rg.id = COALESCE(d.resource_group_id, s.resource_group_id)
LEFT JOIN ingress_gateways i ON i.ingress_gateway_group_id = f.ingress_gateway_group_id
    AND i.execution_environment_id = rg.execution_environment_id AND i.kind = 'kubernetes'
LEFT JOIN ingress_gateway_groups pg ON pg.id = f.previous_ingress_gateway_group_id AND f.url IS NOT NULL
WHERE f.id = ANY(@ids::uuid[]);

-- name: ListIngressesOfTarget :many
SELECT ingress_id FROM ingress_backends WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: ListIngressesOfProject :many
SELECT b.ingress_id, b.entity_type, b.entity_id
FROM sessions s
JOIN ingress_backends b ON b.entity_type = 'session' AND b.entity_id = s.id
WHERE s.project_id = @project_id
UNION ALL
SELECT b.ingress_id, b.entity_type, b.entity_id
FROM deployments d
JOIN ingress_backends b ON b.entity_type = 'deployment' AND b.entity_id = d.id
WHERE d.project_id = @project_id;

-- name: LockDeploymentOfFrontend :one
-- The row lock of the deployment, which every write of its frontends holds, and its active
-- revisions.
SELECT d.desired_state, d.target_revision_id, rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id
FOR UPDATE OF d;

-- name: LockSessionOfFrontend :one
-- The row lock of the session, which every write of its frontends holds.
SELECT state, desired_state, replica_id
FROM sessions
WHERE id = @id::uuid
FOR NO KEY UPDATE;

-- name: ListFrontendRevisionModels :many
-- Whether each revision names a model, for the port rules.
SELECT v.id, EXISTS (SELECT 1 FROM model_revisions m WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL) AS names_model
FROM deployment_revisions v
WHERE v.id = ANY(@revision_ids::uuid[]);

-- name: ListFrontendRevisionPorts :many
SELECT p.deployment_revision_id, p.port, p.protocol
FROM deployment_revision_ports p
WHERE p.deployment_revision_id = ANY(@revision_ids::uuid[])
ORDER BY p.deployment_revision_id, p.position;

-- name: GetDeploymentOfIngress :one
-- The project of the deployment and its active revisions, read before the create of an ingress.
SELECT d.project_id, d.target_revision_id, rg.current_revision_id
FROM deployments d
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
WHERE d.id = @id;

-- name: GetProjectOfSession :one
SELECT project_id::uuid AS project_id FROM sessions WHERE id = @id::uuid;

-- name: ListBackendsOfDeployment :many
-- The ingresses of the deployment and their ports, null for the first port.
SELECT ingress_id, port
FROM ingress_backends
WHERE entity_type = 'deployment' AND entity_id = @deployment_id::uuid;

-- name: HasFrontendOfPort :one
-- Whether the backend of the port of the deployment, null for the first port, has a frontend in
-- the group.
SELECT EXISTS (
    SELECT 1 FROM ingress_backends b
    JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
    WHERE b.entity_type = 'deployment' AND b.entity_id = @deployment_id::uuid AND b.port IS NOT DISTINCT FROM sqlc.narg(port)::integer
      AND f.ingress_gateway_group_id = @ingress_gateway_group_id) AS found;

-- name: LockIngressOfFrontend :one
-- The row lock of an ingress an address is added to, and whether its deletion is wanted.
SELECT (desired_state IS NOT DISTINCT FROM 'purged')::boolean AS purged
FROM ingresses
WHERE id = @id::uuid
FOR SHARE;

-- name: ListIngressesByID :many
SELECT ingress_id, entity_type, entity_id, app_name, port AS target_port
FROM ingress_backends
WHERE ingress_id = ANY(@ids::uuid[]);

-- name: ListFrontendIDsOfIngresses :many
SELECT id
FROM ingress_frontends
WHERE ingress_id = ANY(@ids::uuid[])
ORDER BY created_at DESC, id DESC;

-- name: LockPurgedIngress :one
-- The row lock of an ingress being deleted, which a token issue and a share of it wait for.
SELECT id
FROM ingresses
WHERE id = @id::uuid
FOR UPDATE;

-- name: LockSessionOfIngress :one
SELECT id
FROM sessions
WHERE id = @id::uuid
FOR UPDATE;

-- name: IngressTokenReferred :one
-- Whether a dependency of a deployment group refers to a token of the ingress.
SELECT EXISTS (
    SELECT 1 FROM ingress_access_tokens a
    JOIN deployment_group_dependencies d ON d.access_token_id = a.id
    WHERE a.ingress_id = @ingress_id::uuid) AS found;

-- name: GetIngressGatewayPlace :one
-- The group and the execution environment of an ingress gateway, of a kind the worker writes the
-- addresses on.
SELECT ingress_gateway_group_id, execution_environment_id
FROM ingress_gateways
WHERE id = @id AND kind = 'kubernetes';
