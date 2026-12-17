-- name: BadTopLevel :many
SELECT id FROM domains WHERE description = @description;

-- name: BadCTE :many
WITH picked AS (
    SELECT i.id FROM domains i WHERE i.description = @description ORDER BY i.integration_id LIMIT 10 FOR UPDATE SKIP LOCKED
)
UPDATE domains d SET integration_id = 'x' FROM picked WHERE d.id = picked.id RETURNING d.id;

-- name: BadSubquery :many
SELECT s.id
FROM (SELECT d.id FROM domains d WHERE d.description = @description OFFSET 0) s;

-- name: BadDeepJoin :many
SELECT r.id
FROM virtual_entities v
JOIN entity_memberships m ON m.virtual_entity_id = v.id
JOIN scope_bindings s ON s.virtual_entity_id = m.member_entity_id
JOIN roles r ON r.description = v.entity_type
WHERE v.id = @id;

-- name: GoodDeepIndexed :many
WITH node AS (
    SELECT e.id, e.entity_type, e.entity_id FROM virtual_entities e WHERE e.id = @id
)
SELECT r.id
FROM node
JOIN entity_memberships m ON m.member_entity_id = node.id
JOIN scope_bindings s ON s.virtual_entity_id = m.virtual_entity_id
JOIN roles r ON r.scope_type = node.entity_type AND r.scope_id = node.entity_id;

-- name: GoodDisabled :many
/* @sqlc-vet-disable */
SELECT id FROM domains WHERE description = @description;
