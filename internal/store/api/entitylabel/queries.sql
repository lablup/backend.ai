-- name: SetEntityLabel :one
INSERT INTO entity_labels (entity_type, entity_id, key, value)
VALUES (@entity_type, @entity_id, @key, @value)
ON CONFLICT (entity_type, entity_id, key) DO UPDATE
SET value = EXCLUDED.value,
    updated_at = CASE WHEN entity_labels.value IS DISTINCT FROM EXCLUDED.value THEN now() ELSE entity_labels.updated_at END
RETURNING id, entity_type, entity_id, key, value, created_at, updated_at;

-- name: GetEntityLabel :one
SELECT id, entity_type, entity_id, key, value, created_at, updated_at
FROM entity_labels
WHERE id = @id;

-- name: ListEntityLabelOwners :many
SELECT id, entity_type, entity_id
FROM entity_labels
WHERE id = ANY(@ids::uuid[]);

-- name: PurgeEntityLabel :execrows
DELETE FROM entity_labels
WHERE id = @id;

-- name: LockEntityNode :one
SELECT entity_id
FROM virtual_entities
WHERE entity_type = @entity_type AND entity_id = @entity_id
FOR KEY SHARE;

-- name: IsEntityPurging :one
-- The entities that have the delete lifetime: the target is purging when its row is.
SELECT (
    (@entity_type::text = 'domain' AND EXISTS (SELECT 1 FROM domains WHERE domains.id = @entity_id::uuid AND domains.state = 'purging'))
    OR (@entity_type::text = 'project' AND EXISTS (SELECT 1 FROM projects WHERE projects.id = @entity_id::uuid AND projects.state = 'purging'))
    OR (@entity_type::text = 'user' AND EXISTS (SELECT 1 FROM users WHERE users.id = @entity_id::uuid AND users.state = 'purging'))
    OR (@entity_type::text = 'image' AND EXISTS (SELECT 1 FROM images WHERE images.id = @entity_id::uuid AND images.state = 'purging'))
    OR (@entity_type::text = 'vfolder' AND EXISTS (SELECT 1 FROM vfolders WHERE vfolders.id = @entity_id::uuid AND vfolders.state = 'purging'))
    OR (@entity_type::text = 'network' AND EXISTS (SELECT 1 FROM networks WHERE networks.id = @entity_id::uuid AND networks.state = 'purging'))
    OR (@entity_type::text = 'credential' AND EXISTS (SELECT 1 FROM credentials WHERE credentials.id = @entity_id::uuid AND credentials.state = 'purging'))
    OR (@entity_type::text = 'container_registry' AND EXISTS (SELECT 1 FROM container_registries WHERE container_registries.id = @entity_id::uuid AND container_registries.state = 'purging'))
    OR (@entity_type::text = 'container_registry_namespace' AND EXISTS (SELECT 1 FROM container_registry_namespaces WHERE container_registry_namespaces.id = @entity_id::uuid AND container_registry_namespaces.state = 'purging'))
)::boolean AS purging;
