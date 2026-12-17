-- name: RegistryLogin :many
-- The ready credentials of a registry that hold a login a Pod can pull with: a basic login or a
-- token. A `basic` one comes first.
SELECT r.url, c.type AS credential_kind, c.settings AS credential_settings, c.secret AS credential_secret
FROM container_registries r
JOIN container_registry_credentials rc ON rc.registry_id = r.id
JOIN credentials c ON c.id = rc.credential_id AND c.state = 'ready' AND c.type IN ('basic', 'token')
WHERE r.id = @registry_id AND r.state = 'ready'
ORDER BY c.type, c.id;
