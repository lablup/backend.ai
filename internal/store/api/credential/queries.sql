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

-- name: ListCredentialIDsOfNamespaces :many
SELECT DISTINCT credential_id
FROM container_registry_credential_namespaces
WHERE namespace_id = ANY(@namespace_ids::uuid[]);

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
