-- name: CreateCredential :one
INSERT INTO credentials (name, type, settings, secret)
VALUES (@name, @type, @settings::jsonb, @secret)
RETURNING id, name, type, settings, secret, desired_state, state, created_at, updated_at;

-- name: GetCredential :one
SELECT id, name, type, settings, secret, desired_state, state, created_at, updated_at
FROM credentials
WHERE id = @id;

-- name: LockCredential :one
SELECT id, name, type, settings, secret, desired_state, state, created_at, updated_at
FROM credentials
WHERE id = @id
FOR NO KEY UPDATE;

-- name: UpdateCredential :one
UPDATE credentials
SET name = COALESCE(sqlc.narg(name)::varchar, name),
    settings = COALESCE(sqlc.narg(settings)::jsonb, settings),
    secret = COALESCE(sqlc.narg(secret)::text, secret),
    updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state <> 'purging'
RETURNING id, name, type, settings, secret, desired_state, state, created_at, updated_at;

-- name: RequestPurgeCredential :one
UPDATE credentials
SET desired_state = 'purged', updated_at = now()
WHERE id = @id AND desired_state IS NULL AND state = 'ready'
RETURNING id, name, type, settings, secret, desired_state, state, created_at, updated_at;

-- name: ListCredentialRegistries :many
SELECT credential_id, registry_id
FROM container_registry_credentials
WHERE credential_id = ANY(@credential_ids::uuid[]);

-- name: ListCredentialIDsOfRegistries :many
SELECT credential_id
FROM container_registry_credentials
WHERE registry_id = ANY(@registry_ids::uuid[])
    AND (cardinality(@included::uuid[]) = 0 OR credential_id = ANY(@included::uuid[]))
    AND NOT (credential_id = ANY(@excluded::uuid[]));

-- name: ListCredentialIDsOfScopes :many
-- The credentials the scopes own: the graph rows of an own edge, not of a share.
SELECT DISTINCT member.entity_id AS credential_id
FROM unnest(@scope_types::text[]) WITH ORDINALITY AS t(entity_type, ord)
JOIN unnest(@scope_ids::uuid[]) WITH ORDINALITY AS i(entity_id, ord) ON i.ord = t.ord
JOIN virtual_entities scope ON scope.entity_type = t.entity_type AND scope.entity_id = i.entity_id
JOIN entity_memberships em ON em.virtual_entity_id = scope.id AND NOT em.capped
JOIN virtual_entities member ON member.id = em.member_entity_id AND member.entity_type = 'credential';

-- name: ShareContainerRegistryOfLink :one
SELECT state, desired_state, type
FROM container_registries
WHERE id = @id
FOR SHARE;

-- name: GetCredentialLink :one
SELECT registry_id
FROM container_registry_credentials
WHERE credential_id = @credential_id;

-- name: InsertCredentialLink :execrows
INSERT INTO container_registry_credentials (credential_id, registry_id)
VALUES (@credential_id, @registry_id)
ON CONFLICT (credential_id) DO NOTHING;

-- name: DeleteCredentialLink :execrows
DELETE FROM container_registry_credentials
WHERE credential_id = @credential_id AND registry_id = @registry_id;

-- name: DomainState :one
SELECT state FROM domains WHERE id = @id FOR NO KEY UPDATE;

-- name: ProjectState :one
SELECT state FROM projects WHERE id = @id FOR NO KEY UPDATE;

-- name: UserState :one
SELECT state FROM users WHERE id = @id FOR NO KEY UPDATE;

-- name: GetCredentialServer :one
-- The server a credential serves.
SELECT r.id, r.type, r.url, r.ssl_verify, r.settings, r.state, r.desired_state
FROM container_registry_credentials rc
JOIN container_registries r ON r.id = rc.registry_id
WHERE rc.credential_id = @credential_id;

-- name: DeleteCredentialAccess :exec
DELETE FROM container_registry_credential_namespaces
WHERE credential_id = @credential_id;

-- name: InsertCredentialAccess :execrows
-- A namespace of the server whose purge is not requested and whose name the registry answered.
INSERT INTO container_registry_credential_namespaces (credential_id, namespace_id)
SELECT @credential_id, n.id
FROM container_registry_namespaces n
WHERE n.registry_id = @registry_id AND n.namespace = ANY(@names::text[]) AND n.desired_state IS NULL
ON CONFLICT DO NOTHING;
