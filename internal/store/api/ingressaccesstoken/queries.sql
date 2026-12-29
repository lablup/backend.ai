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

-- name: LockIngressFrontendState :one
SELECT state
FROM ingress_frontends
WHERE id = @id
FOR SHARE;

-- name: CreateIngressAccessToken :one
INSERT INTO ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
VALUES (@ingress_frontend_id, @token_hash, @expires_at)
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
