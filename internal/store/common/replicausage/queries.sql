-- name: Groups :many
-- What each replica group with an approval or an unfinished sessionless replica holds, one row per
-- slot (a group with no slot has one row with no slot). only_group reads one group, even with
-- neither; except_group leaves one out. approved, revision and device_memory replace
-- the stored approval, approved revision and device memory of only_group.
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
        COALESCE(sqlc.narg(revision)::uuid, (o.observed->>'approved_revision_id')::uuid, g.target_revision_id, g.current_revision_id) AS revision_id,
        COALESCE(sqlc.narg(device_memory)::bigint, (o.observed->>'approved_device_memory')::bigint, 0) AS device_memory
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
),
running AS (
    SELECT r.id, r.replica_group_id AS group_id, r.revision_id,
        EXISTS (SELECT 1 FROM resource_allocations al WHERE al.replica_id = r.id AND al.freed_at IS NULL) AS recorded
    FROM scoped s
    JOIN replicas r ON r.replica_group_id = s.id AND r.runtime_id IS NOT NULL AND r.state <> 'terminated'
),
-- What one replica of a revision asks. Whole devices ask their memory, as the group was approved
-- with it, in place of the cuda.mem of the revision.
asks AS (
    SELECT s.id AS group_id, v.id AS revision_id, x.slot_id, x.quantity
    FROM scoped s
    JOIN deployment_revisions v ON v.id = s.revision_id
        OR v.id IN (SELECT n.revision_id FROM running n WHERE n.group_id = s.id)
    CROSS JOIN LATERAL (
        SELECT rs.resource_slot_type_id AS slot_id, rs.quantity
        FROM deployment_revision_resource_slots rs
        JOIN resource_slot_types t ON t.id = rs.resource_slot_type_id
        WHERE rs.deployment_revision_id = v.id AND NOT (v.cuda_devices > 0 AND t.slot_name = 'cuda.mem')
        UNION ALL
        SELECT t.id, v.cuda_devices::numeric * s.device_memory
        FROM resource_slot_types t
        WHERE t.slot_name = 'cuda.mem' AND v.cuda_devices > 0
    ) x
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
        SELECT k.slot_id, k.quantity * s.approved AS approved, 0::numeric AS observed
        FROM asks k
        WHERE k.group_id = s.id AND k.revision_id = s.revision_id
        -- A replica holds what is recorded for it, else what its revision asks.
        UNION ALL
        SELECT al.resource_slot_type_id, 0::numeric, COALESCE(al.used, al.requested)
        FROM running n
        JOIN resource_allocations al ON al.replica_id = n.id AND al.freed_at IS NULL
        WHERE n.group_id = s.id
        UNION ALL
        SELECT k.slot_id, 0::numeric, k.quantity
        FROM running n
        JOIN asks k ON k.group_id = n.group_id AND k.revision_id = n.revision_id
        WHERE n.group_id = s.id AND NOT n.recorded
    ) p
    GROUP BY p.slot_id
) x ON true
LEFT JOIN resource_slot_types t ON t.id = x.slot_id
ORDER BY s.id, t.slot_name;
