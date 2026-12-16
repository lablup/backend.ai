-- name: InsertAuditLogs :many
INSERT INTO audit_logs (
    action_kind, entity_type, operation, action_name, entity_id, created_at, action_id,
    request_id, triggered_by, acted_as, description, duration, client_ip, status
)
SELECT
    sqlc.arg(action_kind)::text, t.entity_type, sqlc.arg(operation)::text, sqlc.arg(action_name)::text, i.entity_id,
    sqlc.arg(created_at)::timestamptz, sqlc.arg(action_id)::uuid, sqlc.arg(request_id)::text, sqlc.arg(triggered_by)::uuid,
    sqlc.arg(acted_as)::uuid, sqlc.arg(description)::text, sqlc.arg(duration_micros)::bigint * interval '1 microsecond',
    (sqlc.narg(client_ip)::text)::inet, sqlc.arg(status)::text
FROM unnest(sqlc.arg(entity_types)::text[]) WITH ORDINALITY AS t(entity_type, n)
JOIN unnest(sqlc.arg(entity_ids)::uuid[]) WITH ORDINALITY AS i(entity_id, n) ON i.n = t.n
RETURNING id;

-- name: InsertUntargetedAuditLog :one
INSERT INTO audit_logs (
    action_kind, entity_type, operation, action_name, created_at, action_id,
    request_id, triggered_by, acted_as, description, duration, client_ip, status
)
VALUES (
    sqlc.arg(action_kind)::text, sqlc.narg(entity_type)::text, sqlc.arg(operation)::text, sqlc.arg(action_name)::text,
    sqlc.arg(created_at)::timestamptz, sqlc.arg(action_id)::uuid, sqlc.arg(request_id)::text, sqlc.arg(triggered_by)::uuid,
    sqlc.arg(acted_as)::uuid, sqlc.arg(description)::text, sqlc.arg(duration_micros)::bigint * interval '1 microsecond',
    (sqlc.narg(client_ip)::text)::inet, sqlc.arg(status)::text
)
RETURNING id;

-- name: InsertAuditLogScopes :exec
INSERT INTO audit_log_scopes (audit_log_id, scope_type, scope_id)
SELECT l.id, s.scope_type, s.scope_id
FROM unnest(sqlc.arg(log_ids)::uuid[]) AS l(id)
CROSS JOIN (
    SELECT st.scope_type, si.scope_id
    FROM unnest(sqlc.arg(scope_types)::text[]) WITH ORDINALITY AS st(scope_type, n)
    JOIN unnest(sqlc.arg(scope_ids)::uuid[]) WITH ORDINALITY AS si(scope_id, n) ON si.n = st.n
) AS s;

-- name: ListAuditMaskingPolicies :many
SELECT target_type, mode, ipv4_prefix, ipv6_prefix
FROM client_ip_masking_policies
WHERE target_type IN ('default', 'audit_logs');
