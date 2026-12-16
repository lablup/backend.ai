-- name: PreviousObservedStates :many
-- The observed state before each observation of ids, for the same external object: empty for the first.
SELECT o.id, COALESCE((
    SELECT p.observed_state
    FROM runtime_observations p
    WHERE p.target_id = o.target_id AND p.runtime_object_id = o.runtime_object_id
        AND (p.created_at, p.id) < (o.created_at, o.id)
    ORDER BY p.created_at DESC, p.id DESC
    LIMIT 1
)::text, '')::text AS from_state
FROM runtime_observations o
WHERE o.id = ANY(@ids::uuid[]);
