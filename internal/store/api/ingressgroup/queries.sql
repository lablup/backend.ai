-- name: CreateIngressGroup :one
INSERT INTO ingress_groups (name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default)
VALUES (@name, @purpose, @network, sqlc.narg(wildcard_domain), @https_ports::integer[], @tcp_ports::integer[], @allowed_client_ips::cidr[], @is_default::boolean)
RETURNING id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at;

-- name: GetIngressGroup :one
SELECT id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at
FROM ingress_groups
WHERE id = @id;

-- name: GetIngressGroups :many
SELECT id, name, purpose, network, wildcard_domain, https_ports, tcp_ports, allowed_client_ips, is_default, created_at, updated_at
FROM ingress_groups
WHERE id = ANY(@ids::uuid[]);

-- name: LockDefaultIngressGroup :exec
SELECT pg_advisory_xact_lock(hashtextextended('ingress_group_default:' || @purpose::text, 0));

-- name: ClearDefaultIngressGroup :many
UPDATE ingress_groups
SET is_default = false,
    updated_at = now()
WHERE is_default AND purpose = @purpose
RETURNING id;
