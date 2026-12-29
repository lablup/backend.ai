-- name: CreateClientIPMaskingPolicy :one
INSERT INTO client_ip_masking_policies (target_type, mode, ipv4_prefix, ipv6_prefix)
VALUES (@target_type, @mode, sqlc.narg(ipv4_prefix), sqlc.narg(ipv6_prefix))
RETURNING id, target_type, mode, ipv4_prefix, ipv6_prefix, created_at, updated_at;

-- name: GetClientIPMaskingPolicy :one
SELECT id, target_type, mode, ipv4_prefix, ipv6_prefix, created_at, updated_at
FROM client_ip_masking_policies
WHERE id = @id;

-- name: LockClientIPMaskingPolicy :one
SELECT id, target_type, mode, ipv4_prefix, ipv6_prefix, created_at, updated_at
FROM client_ip_masking_policies
WHERE id = @id
FOR UPDATE;

-- name: UpdateClientIPMaskingPolicy :one
UPDATE client_ip_masking_policies
SET mode = COALESCE(sqlc.narg(mode)::varchar, mode),
    ipv4_prefix = CASE
        WHEN @clear_ipv4_prefix::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(ipv4_prefix)::smallint, ipv4_prefix)
    END,
    ipv6_prefix = CASE
        WHEN @clear_ipv6_prefix::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(ipv6_prefix)::smallint, ipv6_prefix)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id, target_type, mode, ipv4_prefix, ipv6_prefix, created_at, updated_at;

-- name: PurgeClientIPMaskingPolicy :execrows
DELETE FROM client_ip_masking_policies
WHERE id = @id;

-- name: ListAuditMaskingPolicies :many
SELECT target_type, mode, ipv4_prefix, ipv6_prefix
FROM client_ip_masking_policies
WHERE target_type IN ('default', 'audit_logs');
