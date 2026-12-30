-- name: GetIngressFrontendTarget :one
SELECT b.entity_type, b.entity_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE f.id = @id;

-- name: GetIngressAccessTokenTarget :one
SELECT b.entity_type, b.entity_id
FROM ingress_access_tokens t
JOIN ingress_frontends f ON f.id = t.ingress_frontend_id
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE t.id = @id;

-- The reads that name the requirement of an operation: they answer no row instead of an error.
-- name: LookupIngressFrontendTarget :many
SELECT b.entity_type, b.entity_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE f.id = @id;

-- name: LookupIngressAccessTokenOwner :many
SELECT b.entity_type, b.entity_id, t.user_id
FROM ingress_access_tokens t
JOIN ingress_frontends f ON f.id = t.ingress_frontend_id
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE t.id = @id;

-- name: LockIngressFrontendState :one
SELECT state
FROM ingress_frontends
WHERE id = @id
FOR SHARE;

-- name: CreateIngressAccessToken :one
INSERT INTO ingress_access_tokens (ingress_frontend_id, token_hash, expires_at, user_id)
VALUES (@ingress_frontend_id, @token_hash, @expires_at, @user_id)
RETURNING id, ingress_frontend_id, expires_at, user_id, deployment_group_id, created_at;

-- name: GetIngressAccessToken :one
SELECT id, ingress_frontend_id, expires_at, user_id, deployment_group_id, created_at
FROM ingress_access_tokens
WHERE id = @id;

-- name: LockIngressAccessToken :one
SELECT id, ingress_frontend_id, expires_at, user_id, deployment_group_id, created_at
FROM ingress_access_tokens
WHERE id = @id
FOR UPDATE;

-- name: PurgeIngressAccessToken :execrows
DELETE FROM ingress_access_tokens
WHERE id = @id;

-- The frontend of an address in the authenticated group of the ingress of a component token. The
-- names and ports of the claims are the current and the previous ones.
-- name: LookupAppFrontend :many
SELECT f.id, b.entity_type, b.entity_id
FROM ingress_groups g
JOIN ingresses i ON i.ingress_group_id = g.id
JOIN ingress_component_tokens c ON c.ingress_id = i.id
JOIN ingress_frontend_subdomains s ON s.ingress_group_id = g.id
JOIN ingress_frontend_ports p ON p.ingress_frontend_id = s.ingress_frontend_id AND p.ingress_group_id = g.id
JOIN ingress_frontends f ON f.id = s.ingress_frontend_id
JOIN ingress_backends b ON b.id = f.ingress_backend_id
WHERE g.wildcard_domain = @domain::text AND g.purpose = 'authenticated'
  AND c.token_hash = @component_token_hash
  AND s.subdomain = @subdomain AND p.port = @port
LIMIT 1;

-- name: GetAppAccessToken :many
SELECT ingress_frontend_id, token_hash, expires_at, user_id
FROM ingress_access_tokens
WHERE id = @id;

-- name: LookupAppAccessToken :many
SELECT ingress_frontend_id, token_hash, expires_at, user_id
FROM ingress_access_tokens
WHERE ingress_frontend_id = @ingress_frontend_id AND token_hash = @token_hash;

-- name: GetAppTokenUser :many
SELECT id, domain_id, role::text AS role, (is_active AND state = 'ready')::boolean AS active
FROM users
WHERE id = @id;

-- The login session of the app cookie of a frontend. The code and the state of a login are other
-- columns and are not the app cookie.
-- name: LookupAppLogin :many
SELECT login_session_id
FROM ingress_access_logins
WHERE cookie_hash = @cookie_hash AND ingress_frontend_id = @ingress_frontend_id;
