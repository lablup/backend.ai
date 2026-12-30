-- name: GetTokenIngress :one
SELECT id, entity_type, entity_id
FROM ingresses
WHERE id = @id;

-- name: GetIngressAccessTokenOwner :one
SELECT ingress_id
FROM ingress_access_tokens
WHERE id = @id;

-- The share lock makes a termination request of the target wait for the issue to commit, and the
-- issue wait for the request and read what it wrote.
-- name: LockTokenSession :one
SELECT (desired_state = 'terminated' OR state IN ('terminated', 'cancelled'))::boolean AS ending
FROM sessions
WHERE id = @id
FOR SHARE;

-- name: LockTokenDeployment :one
SELECT (desired_state = 'terminated')::boolean AS ending
FROM deployments
WHERE id = @id
FOR SHARE;

-- name: LockTokenIngress :one
SELECT (desired_state IS NOT DISTINCT FROM 'purged')::boolean AS purged
FROM ingresses
WHERE id = @id
FOR SHARE;

-- name: CreateIngressAccessToken :one
INSERT INTO ingress_access_tokens (ingress_id, token_hash, expires_at, user_id)
VALUES (@ingress_id, @token_hash, @expires_at, sqlc.narg(user_id))
RETURNING id, ingress_id, expires_at, user_id, created_at;

-- name: GetIngressAccessToken :one
SELECT id, ingress_id, expires_at, user_id, created_at
FROM ingress_access_tokens
WHERE id = @id;

-- name: LockIngressAccessToken :one
SELECT id, ingress_id, expires_at, user_id, created_at
FROM ingress_access_tokens
WHERE id = @id
FOR UPDATE;

-- name: IngressAccessTokenReferred :one
SELECT EXISTS (SELECT 1 FROM deployment_group_dependencies WHERE access_token_id = @id::uuid) AS found;

-- name: PurgeIngressAccessToken :execrows
DELETE FROM ingress_access_tokens
WHERE id = @id;

-- The frontend of an address in the authenticated group of the ingress gateway of a component token. The
-- names and ports of the claims are the current and the previous ones.
-- name: LookupAppFrontend :many
SELECT f.id, f.ingress_id
FROM ingress_gateway_groups g
JOIN ingress_gateways i ON i.ingress_gateway_group_id = g.id
JOIN ingress_component_tokens c ON c.ingress_gateway_id = i.id
JOIN ingress_frontend_subdomains s ON s.ingress_gateway_group_id = g.id
JOIN ingress_frontend_ports p ON p.ingress_frontend_id = s.ingress_frontend_id AND p.ingress_gateway_group_id = g.id
JOIN ingress_frontends f ON f.id = s.ingress_frontend_id
WHERE g.wildcard_domain = @domain::text AND g.purpose = 'authenticated'
  AND c.token_hash = @component_token_hash
  AND s.subdomain = @subdomain AND p.port = @port
LIMIT 1;

-- name: GetAppAccessToken :many
SELECT ingress_id, token_hash, expires_at, user_id
FROM ingress_access_tokens
WHERE id = @id;

-- name: LookupAppAccessToken :many
SELECT ingress_id, token_hash, expires_at, user_id
FROM ingress_access_tokens
WHERE ingress_id = @ingress_id AND token_hash = @token_hash;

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

-- The frontend of an address in an authenticated group, for a login check, which has no
-- component token. A wildcard domain is that of one group.
-- name: LookupAuthenticatedFrontend :many
SELECT f.id, f.ingress_id
FROM ingress_gateway_groups g
JOIN ingress_frontend_subdomains s ON s.ingress_gateway_group_id = g.id
JOIN ingress_frontend_ports p ON p.ingress_frontend_id = s.ingress_frontend_id AND p.ingress_gateway_group_id = g.id
JOIN ingress_frontends f ON f.id = s.ingress_frontend_id
WHERE g.wildcard_domain = @domain::text AND g.purpose = 'authenticated'
  AND s.subdomain = @subdomain AND p.port = @port
LIMIT 1;

-- name: CreateIngressAccessLogin :exec
INSERT INTO ingress_access_logins (ingress_frontend_id, ingress_id, login_session_id, code_hash, code_expires_at, state_hash, return_path)
VALUES (@ingress_frontend_id, @ingress_id, @login_session_id, @code_hash, @code_expires_at, @state_hash, @return_path);

-- The login session of a code. ExchangeAppCode decides whether the code is taken.
-- name: LookupAppCode :many
SELECT login_session_id
FROM ingress_access_logins
WHERE code_hash = @code_hash;

-- Takes a code once: a second request waits for the row and no longer finds the code. The code
-- and its expiry are removed together.
-- name: ExchangeAppCode :one
UPDATE ingress_access_logins
SET code_hash = NULL, code_expires_at = NULL, cookie_hash = @cookie_hash
WHERE code_hash = @code_hash AND state_hash = @state_hash
  AND ingress_frontend_id = @ingress_frontend_id AND login_session_id = @login_session_id
  AND code_expires_at > @now
RETURNING return_path;
