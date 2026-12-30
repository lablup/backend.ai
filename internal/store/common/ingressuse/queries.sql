-- name: LockDefaultExclusive :exec
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: LockDefaultShared :exec
SELECT pg_advisory_xact_lock_shared(hashtextextended(@key::text, 0));

-- name: GetDefaultGroup :one
SELECT id::uuid AS id
FROM ingress_groups
WHERE is_default AND purpose = @purpose;

-- name: InsertRelation :execrows
INSERT INTO entity_ingress_group_relations (ingress_group_id, entity_type, entity_id)
VALUES (@ingress_group_id::uuid, @entity_type, @entity_id::uuid)
ON CONFLICT DO NOTHING;
