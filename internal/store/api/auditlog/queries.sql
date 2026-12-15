-- name: ListAuditLogScopes :many
SELECT audit_log_id, scope_type, scope_id
FROM audit_log_scopes
WHERE audit_log_id = ANY(@log_ids::uuid[])
ORDER BY audit_log_id, scope_type, scope_id;

-- name: ListAuditLogMaskingPolicies :many
SELECT target_type, mode, ipv4_prefix, ipv6_prefix
FROM client_ip_masking_policies
WHERE target_type IN ('default', 'audit_logs');
