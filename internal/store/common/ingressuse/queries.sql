-- name: LockDefaultExclusive :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: LockDefaultShared :exec
SELECT pg_advisory_xact_lock_shared(hashtextextended(@key::text, 0));

-- name: GetDefaultGroup :one
SELECT id::uuid AS id
FROM ingress_gateway_groups
WHERE is_default AND purpose = @purpose;

-- name: InsertRelation :execrows
INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
VALUES (@ingress_gateway_group_id::uuid, @entity_type, @entity_id::uuid)
ON CONFLICT DO NOTHING;

-- name: LockRelationGroup :one
-- It waits for the frontend creates and moves that hold the group FOR SHARE, and one that comes
-- later waits for it and reads the relations it committed.
SELECT id::uuid AS id
FROM ingress_gateway_groups
WHERE id = @id::uuid
FOR NO KEY UPDATE;

-- name: HasRelation :one
SELECT EXISTS (
    SELECT 1 FROM entity_ingress_gateway_group_relations
    WHERE ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND entity_type = @entity_type AND entity_id = @entity_id::uuid) AS found;

-- name: DeleteRelation :execrows
DELETE FROM entity_ingress_gateway_group_relations
WHERE ingress_gateway_group_id = @ingress_gateway_group_id::uuid AND entity_type = @entity_type AND entity_id = @entity_id::uuid;
