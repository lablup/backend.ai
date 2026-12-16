-- name: ListAuditLogScopes :many
SELECT audit_log_id, scope_type, scope_id
FROM audit_log_scopes
WHERE audit_log_id = ANY(@log_ids::uuid[])
ORDER BY audit_log_id, scope_type, scope_id;

