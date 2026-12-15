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

-- name: DeleteEntityLabel :execrows
DELETE FROM entity_labels
WHERE id = @id;

-- name: LockEntityNode :one
SELECT entity_id
FROM virtual_entities
WHERE entity_type = @entity_type AND entity_id = @entity_id
FOR KEY SHARE;
