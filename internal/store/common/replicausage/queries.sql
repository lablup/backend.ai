-- name: Groups :many
-- What each replica group with an approval or an unfinished sessionless replica holds, one row per
-- slot (a group with no slot has one row with no slot). only_group reads one group, even with
-- neither; except_group leaves one out. approved and revision replace the stored approval and
-- approved revision of only_group.
WITH held AS (
    SELECT id FROM replica_groups WHERE state <> 'terminated' AND approved_replica_count > 0
    UNION
    SELECT replica_group_id FROM replicas WHERE runtime_id IS NOT NULL AND state <> 'terminated'
    UNION
    SELECT sqlc.narg(only_group)::uuid
),
scoped AS (
    SELECT g.id, d.owner_id, d.project_id, d.domain_id, d.resource_group_id,
        COALESCE(sqlc.narg(approved)::int, g.approved_replica_count) AS approved,
        COALESCE(sqlc.narg(revision)::uuid, (o.observed->>'approved_revision_id')::uuid, g.target_revision_id, g.current_revision_id) AS revision_id
    FROM held h
    JOIN replica_groups g ON g.id = h.id
    JOIN deployments d ON d.id = g.deployment_id
    LEFT JOIN runtime_objects o ON o.external_kind = 'replica_group_runtime' AND o.external_id = g.id::text
    WHERE (sqlc.narg(only_group)::uuid IS NULL OR g.id = sqlc.narg(only_group)::uuid)
        AND (sqlc.narg(except_group)::uuid IS NULL OR g.id <> sqlc.narg(except_group)::uuid)
        AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id)::uuid)
        AND (sqlc.narg(project_id)::uuid IS NULL OR d.project_id = sqlc.narg(project_id)::uuid)
        AND (sqlc.narg(domain_id)::uuid IS NULL OR d.domain_id = sqlc.narg(domain_id)::uuid)
        AND (sqlc.narg(resource_group_id)::uuid IS NULL OR d.resource_group_id = sqlc.narg(resource_group_id)::uuid)
)
SELECT s.id, s.owner_id, s.project_id, s.domain_id,
    COALESCE(s.resource_group_id, '00000000-0000-0000-0000-000000000000')::uuid AS resource_group_id,
    GREATEST(s.approved, (
        SELECT count(*) FROM replicas r WHERE r.replica_group_id = s.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'
    ))::int AS replicas,
    COALESCE(x.slot_id, '00000000-0000-0000-0000-000000000000')::uuid AS slot_id,
    COALESCE(t.slot_name, '')::text AS slot_name,
    trim_scale(COALESCE(x.quantity, 0))::text AS quantity
FROM scoped s
LEFT JOIN LATERAL (
    SELECT p.slot_id, GREATEST(sum(p.approved), sum(p.observed)) AS quantity
    FROM (
        SELECT rs.resource_slot_type_id AS slot_id, rs.quantity * s.approved AS approved, 0::numeric AS observed
        FROM deployment_revision_resource_slots rs
        WHERE rs.deployment_revision_id = s.revision_id
        UNION ALL
        SELECT rs.resource_slot_type_id, 0::numeric, rs.quantity
        FROM replicas r
        JOIN deployment_revision_resource_slots rs ON rs.deployment_revision_id = r.revision_id
        WHERE r.replica_group_id = s.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'
    ) p
    GROUP BY p.slot_id
) x ON true
LEFT JOIN resource_slot_types t ON t.id = x.slot_id
ORDER BY s.id, t.slot_name;
