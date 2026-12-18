-- name: InsertRuntimeObject :one
INSERT INTO runtime_objects (external_kind, external_id, target_type, target_id)
VALUES (@external_kind, @external_id, @target_type, @target_id)
ON CONFLICT (external_kind, external_id) DO NOTHING
RETURNING id;

-- name: GetRuntimeObject :one
SELECT o.id, o.external_kind, o.external_id, o.target_type, o.target_id, o.observed_state, o.observed_at, o.observed
FROM runtime_objects o
WHERE o.external_kind = @external_kind AND o.external_id = @external_id;

-- name: LockRuntimeObject :one
SELECT o.id, o.external_kind, o.external_id, o.target_type, o.target_id, o.observed_state, o.observed_at, o.observed
FROM runtime_objects o
WHERE o.external_kind = @external_kind AND o.external_id = @external_id
FOR UPDATE;

-- name: UpdateRuntimeObjectObservation :exec
UPDATE runtime_objects
SET observed_state = @observed_state, observed_at = @observed_at, observed = @observed
WHERE id = @id;

-- name: MergeRuntimeObjectObserved :execrows
UPDATE runtime_objects
SET observed = observed || @patch::jsonb
WHERE external_kind = @external_kind AND external_id = @external_id;

-- name: InsertRuntimeObservation :exec
INSERT INTO runtime_observations (runtime_object_id, target_type, target_id, observed_state, observed_at, observed)
VALUES (@runtime_object_id, @target_type, @target_id, @observed_state, @observed_at, @observed);

-- name: ListRuntimeObjectsByTarget :many
SELECT o.id, o.external_kind, o.external_id, o.target_type, o.target_id, o.observed_state, o.observed_at, o.observed
FROM runtime_objects o
WHERE o.target_type = @target_type AND o.target_id = @target_id
ORDER BY o.id;

-- name: DeleteRuntimeObjectsByTargets :execrows
DELETE FROM runtime_objects o
USING (SELECT unnest(@target_types::text[]) AS target_type, unnest(@target_ids::uuid[]) AS target_id) t
WHERE o.target_type = t.target_type AND o.target_id = t.target_id;
