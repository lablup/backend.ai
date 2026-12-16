-- name: ListAuditLogScopes :many
SELECT audit_log_id, scope_type, scope_id
FROM audit_log_scopes
WHERE audit_log_id = ANY(@log_ids::uuid[])
ORDER BY audit_log_id, scope_type, scope_id;

-- name: ListAuditLogMaskingPolicies :many
SELECT target_type, mode, ipv4_prefix, ipv6_prefix
FROM client_ip_masking_policies
WHERE target_type IN ('default', 'audit_logs');

-- name: AuditLogExists :one
SELECT EXISTS (SELECT 1 FROM audit_logs WHERE id = @id::uuid) AS found;

-- name: ListAuditLogOwnerCandidates :many
-- The entity the record is about, each scope it recorded and the user who triggered it.
SELECT entity_type::varchar AS owner_type, entity_id::uuid AS owner_id
FROM audit_logs
WHERE id = @id::uuid AND entity_type IS NOT NULL AND entity_id IS NOT NULL
UNION ALL
SELECT scope_type::varchar, scope_id::uuid
FROM audit_log_scopes
WHERE audit_log_id = @id::uuid
UNION ALL
SELECT 'user'::varchar, triggered_by::uuid
FROM audit_logs
WHERE id = @id::uuid
  AND triggered_by ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$';

-- name: CountAuditLogScopes :one
SELECT count(*) FROM audit_log_scopes WHERE audit_log_id = @audit_log_id::uuid;

-- name: PageAuditLogScopes :many
SELECT scope_type, scope_id
FROM audit_log_scopes
WHERE audit_log_id = @audit_log_id::uuid
ORDER BY scope_type, scope_id
LIMIT @row_limit::int OFFSET @row_offset::int;
