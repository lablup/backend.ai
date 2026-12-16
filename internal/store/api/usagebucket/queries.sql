-- name: ListDomainUsageBucketSlots :many
SELECT s.usage_bucket_id, t.slot_name, s.resource_usage::text AS resource_usage, s.capacity::text AS capacity
FROM domain_usage_bucket_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.usage_bucket_id = ANY(@bucket_ids::uuid[])
ORDER BY s.usage_bucket_id, t.slot_name;

-- name: ListProjectUsageBucketSlots :many
SELECT s.usage_bucket_id, t.slot_name, s.resource_usage::text AS resource_usage, s.capacity::text AS capacity
FROM project_usage_bucket_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.usage_bucket_id = ANY(@bucket_ids::uuid[])
ORDER BY s.usage_bucket_id, t.slot_name;

-- name: ListUserUsageBucketSlots :many
SELECT s.usage_bucket_id, t.slot_name, s.resource_usage::text AS resource_usage, s.capacity::text AS capacity
FROM user_usage_bucket_slots s
JOIN resource_slot_types t ON t.id = s.resource_slot_type_id
WHERE s.usage_bucket_id = ANY(@bucket_ids::uuid[])
ORDER BY s.usage_bucket_id, t.slot_name;
