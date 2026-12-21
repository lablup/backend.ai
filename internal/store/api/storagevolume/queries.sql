-- name: GetStorageVolume :one
SELECT id, name, storage_backend_id, storage_group_id, status_stale_after, usage_exposure, state, deleted_at, created_at, updated_at
FROM storage_volumes
WHERE id = @id;

-- name: LockStorageVolume :one
SELECT id
FROM storage_volumes
WHERE id = @id
FOR UPDATE;

-- name: UpdateStorageVolume :one
UPDATE storage_volumes
SET status_stale_after = COALESCE(sqlc.narg(status_stale_after_seconds)::int * interval '1 second', status_stale_after),
    usage_exposure = COALESCE(sqlc.narg(usage_exposure)::varchar[], usage_exposure),
    storage_group_id = CASE
        WHEN @clear_storage_group::boolean THEN NULL
        ELSE COALESCE(sqlc.narg(storage_group_id), storage_group_id)
    END,
    updated_at = now()
WHERE id = @id
RETURNING id;

-- name: SoftDeleteStorageVolume :one
UPDATE storage_volumes
SET state = 'deleted', deleted_at = now(), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id;

-- name: RestoreStorageVolume :one
UPDATE storage_volumes
SET state = 'ready', deleted_at = NULL, updated_at = now()
WHERE id = @id AND state = 'deleted'
RETURNING id;

-- name: ListMyStorageVolumePermissions :many
WITH my_projects AS (
    SELECT pn.entity_id AS project_id
    FROM virtual_entities un
    JOIN entity_memberships em ON em.member_entity_id = un.id
    JOIN virtual_entities pn ON pn.id = em.virtual_entity_id AND pn.entity_type = 'project'
    JOIN projects pr ON pr.id = pn.entity_id AND pr.state = 'ready'
    WHERE un.entity_type = 'user' AND un.entity_id = @user_id
),
applied AS (
    SELECT a.storage_group_id::uuid AS storage_group_id, a.storage_policy_id::uuid AS storage_policy_id
    FROM user_storage_group_assignments a
    WHERE a.user_id = @user_id AND a.storage_policy_id IS NOT NULL
    UNION ALL
    SELECT a.storage_group_id, a.storage_policy_id
    FROM project_storage_group_assignments a
    WHERE a.project_id IN (SELECT project_id FROM my_projects) AND a.storage_policy_id IS NOT NULL
    UNION ALL
    SELECT a.storage_group_id, a.storage_policy_id
    FROM domain_storage_group_assignments a
    WHERE a.domain_id = @domain_id AND a.storage_policy_id IS NOT NULL
    UNION ALL
    SELECT NULL::uuid, u.storage_policy_id
    FROM users u
    WHERE u.id = @user_id AND u.storage_policy_id IS NOT NULL
    UNION ALL
    SELECT NULL::uuid, p.storage_policy_id
    FROM projects p
    WHERE p.id IN (SELECT project_id FROM my_projects) AND p.storage_policy_id IS NOT NULL
    UNION ALL
    SELECT NULL::uuid, d.storage_policy_id
    FROM domains d
    WHERE d.id = @domain_id AND d.storage_policy_id IS NOT NULL
)
SELECT v.id, v.name,
       COALESCE(array_agg(DISTINCT perm) FILTER (WHERE perm IS NOT NULL), '{}')::varchar[] AS permissions
FROM storage_volumes v
JOIN applied ap ON ap.storage_group_id IS NULL OR ap.storage_group_id = v.storage_group_id
JOIN storage_policies sp ON sp.id = ap.storage_policy_id
LEFT JOIN LATERAL unnest(sp.permissions) AS perm ON true
WHERE v.state = 'ready'
  AND (sqlc.narg(volume_ids)::uuid[] IS NULL OR v.id = ANY(sqlc.narg(volume_ids)::uuid[]))
GROUP BY v.id, v.name
HAVING count(perm) > 0
ORDER BY v.name, v.id;
