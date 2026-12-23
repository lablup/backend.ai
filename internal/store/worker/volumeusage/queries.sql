-- name: ListUsageTargets :many
-- One ready volume of each name, the oldest id first, with the computation that has not ended.
SELECT DISTINCT ON (v.name) v.id, v.name, COALESCE(v.usage_operation_id, '')::text AS operation_id
FROM storage_volumes v
WHERE v.state = 'ready' AND v.name = ANY(@names::text[])
ORDER BY v.name, v.id;

-- name: BeginUsageOperation :execrows
-- Records the computation of a volume that has none.
UPDATE storage_volumes
SET usage_operation_id = @operation_id::varchar
WHERE id = @id AND state = 'ready' AND usage_operation_id IS NULL;

-- name: LockUsageOperation :many
-- When the stored usages of the volume were computed, locked while the computation is the recorded one.
SELECT v.usage_computed_at
FROM storage_volumes v
WHERE v.id = @id AND v.usage_operation_id = @operation_id::varchar
FOR NO KEY UPDATE;

-- name: EndUsageOperation :execrows
UPDATE storage_volumes
SET usage_operation_id = NULL
WHERE id = @id AND usage_operation_id = @operation_id::varchar;

-- name: SetUsageComputedAt :exec
UPDATE storage_volumes
SET usage_computed_at = @computed_at::timestamptz
WHERE id = @id;

-- name: DeleteGoneUsages :exec
DELETE FROM storage_volume_quota_scope_usages u
WHERE u.storage_volume_id = @storage_volume_id AND NOT (u.quota_scope_id = ANY(@quota_scope_ids::text[]));

-- name: UpsertUsages :exec
-- Writes the usages of a JSON object of quota scope id to bytes. A row of the same bytes is left as it is.
INSERT INTO storage_volume_quota_scope_usages AS u (storage_volume_id, quota_scope_id, used_bytes)
SELECT @storage_volume_id::uuid, s.key, s.value::bigint
FROM jsonb_each_text(@usages::jsonb) s
ON CONFLICT (storage_volume_id, quota_scope_id) DO UPDATE
SET used_bytes = EXCLUDED.used_bytes
WHERE u.used_bytes <> EXCLUDED.used_bytes;
