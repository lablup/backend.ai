-- name: GetIngressFrontendTarget :one
SELECT b.entity_type, b.entity_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE f.id = @id;

-- name: ListIngressFrontendsByID :many
SELECT f.id, f.ingress_group_id, g.name AS group_name, g.purpose, g.network,
       b.entity_type, b.entity_id, b.app_name, b.port AS target_port,
       f.subdomain, f.port, f.url, f.state, f.failure_reason, f.changed_at, f.created_at, f.updated_at
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
JOIN ingress_groups g ON g.id = f.ingress_group_id
WHERE f.id = ANY(@ids::uuid[]);

-- name: ListIngressBackendsOfTarget :many
SELECT id FROM ingress_backends WHERE entity_type = @entity_type AND entity_id = @entity_id;

-- name: ListIngressFrontendTargetsOfGroup :many
SELECT DISTINCT b.entity_type, b.entity_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE f.ingress_group_id = @ingress_group_id;

-- name: ListIngressFrontendsOfGroupTargets :many
SELECT f.id
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE f.ingress_group_id = @ingress_group_id AND b.entity_id = ANY(@entity_ids::uuid[]);
