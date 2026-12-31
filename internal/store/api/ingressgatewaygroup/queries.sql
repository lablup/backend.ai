-- name: CreateIngressGatewayGroup :one
INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default)
VALUES (@name, @purpose, @network, sqlc.narg(wildcard_domain), @https_ports::integer[], @tcp_ports::integer[], @allowed_client_ips::cidr[], @is_default::boolean)
RETURNING id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at;

-- name: GetIngressGatewayGroup :one
SELECT id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at
FROM ingress_gateway_groups
WHERE id = @id;

-- name: GetIngressGatewayGroups :many
SELECT id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at
FROM ingress_gateway_groups
WHERE id = ANY(@ids::uuid[]);

-- name: ClearDefaultIngressGatewayGroup :many
UPDATE ingress_gateway_groups
SET is_default = false,
    updated_at = now()
WHERE is_default AND purpose = @purpose
RETURNING id;

-- name: LockIngressGatewayGroup :one
SELECT id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at
FROM ingress_gateway_groups
WHERE id = @id
FOR UPDATE;

-- name: LockDefaultMoveGroups :exec
-- The group that takes the default mark and the one that has it, in the order of their ids, as
-- ingressclaim locks the groups of a frontend.
SELECT id
FROM ingress_gateway_groups
WHERE id = @id OR (is_default AND purpose = @purpose)
ORDER BY id
FOR UPDATE;

-- name: UpdateIngressGatewayGroup :one
UPDATE ingress_gateway_groups
SET name = @name,
    network = @network,
    wildcard_domain = sqlc.narg(wildcard_domain),
    https_ports = @https_ports::integer[],
    tcp_ports = @tcp_ports::integer[],
    allowed_client_ips = @allowed_client_ips::cidr[],
    is_default = @is_default::boolean,
    updated_at = now()
WHERE id = @id
RETURNING id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at;

-- name: IngressGatewayGroupPortsInUse :one
-- Whether a frontend holds one of the ports in the group, as its current or its previous port.
SELECT EXISTS (
    SELECT 1 FROM ingress_frontend_ports
    WHERE ingress_gateway_group_id = @ingress_gateway_group_id AND port = ANY(@ports::integer[]));

-- name: PendIngressGatewayGroupFrontends :exec
-- The frontends with an address in the group, or with one of the ports when every_port is false,
-- wait for the worker again. A releasing one stays.
-- The rows are locked in the order of their ids, as every write of several frontends locks them.
WITH locked AS MATERIALIZED (
    SELECT f.id
    FROM ingress_frontends f
    WHERE f.state <> 'releasing'
      AND ((f.ingress_gateway_group_id = @ingress_gateway_group_id AND (@every_port::boolean OR f.port = ANY(@ports::integer[])))
        OR (f.previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND (@every_port::boolean OR f.previous_port = ANY(@ports::integer[]))))
    ORDER BY f.id
    FOR NO KEY UPDATE OF f)
UPDATE ingress_frontends
SET state = 'pending',
    failure_reason = NULL,
    changed_at = now(),
    updated_at = now()
WHERE id IN (SELECT id FROM locked);

-- name: IngressGatewayGroupHasFrontends :one
SELECT EXISTS (
    SELECT 1 FROM ingress_frontends
    WHERE ingress_gateway_group_id = @ingress_gateway_group_id OR previous_ingress_gateway_group_id = @ingress_gateway_group_id::uuid);

-- name: IngressGatewayGroupHasIngressGateways :one
SELECT EXISTS (SELECT 1 FROM ingress_gateways WHERE ingress_gateway_group_id = @ingress_gateway_group_id);

-- name: IngressGatewayGroupHasPresets :one
SELECT EXISTS (SELECT 1 FROM deployment_revision_preset_ingress_frontends WHERE ingress_gateway_group_id = @ingress_gateway_group_id);

-- name: DeleteIngressGatewayGroup :execrows
DELETE FROM ingress_gateway_groups
WHERE id = @id;

-- name: GetRelationDomain :one
SELECT state, desired_state FROM domains WHERE id = @id::uuid FOR SHARE;

-- name: GetRelationProject :one
SELECT state, desired_state FROM projects WHERE id = @id::uuid FOR SHARE;
