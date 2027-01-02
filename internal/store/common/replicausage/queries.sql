-- name: Groups :many
-- What each replica group with an approval or an unfinished sessionless replica holds, one row per
-- slot (a group with no slot has one row with no slot). only_group reads one group, even with
-- neither; except_group leaves one out. approved, revision, device_memory, surge and previous_*
-- replace the approval of only_group. While the group still has the revision it is replacing,
-- it holds the surge of the new one beside the old one of the approved number without that surge,
-- and of what it held of the old one at least: a scale during a replacement grows the replicas of
-- both revisions. A way back is a replacement too: while a replica of another revision than the
-- approved one is starting or running, that revision counts the same way, the largest one of each
-- slot when there are several.
-- placing_group is the group of the replica whose session is being placed: while its sessions are
-- replaced, that session takes one of the places no replica of the environment fills.
-- holding are the states of a session that counts against the limits.
WITH held AS (
    SELECT id FROM replica_groups WHERE state <> 'terminated' AND approved_replica_count > 0
    UNION
    SELECT replica_group_id FROM replicas WHERE runtime_id IS NOT NULL AND state <> 'terminated'
    UNION
    SELECT sqlc.narg(only_group)::uuid
),
-- The replicas of sessions of a group that have not ended, and those of them whose session counts
-- against the limits of sessions.
sessions_of AS (
    SELECT h.id,
        count(*) FILTER (WHERE EXISTS (
            SELECT 1 FROM sessions s WHERE s.replica_id = r.id AND s.state = ANY(@holding::text[])
        )) AS holding
    FROM held h
    JOIN replicas r ON r.replica_group_id = h.id AND r.runtime_id IS NULL AND r.state <> 'terminated'
    GROUP BY h.id
),
stored AS (
    SELECT g.id, d.owner_id, d.project_id, d.domain_id, d.resource_group_id,
        (x.id IS NOT NULL)::boolean AS migrating,
        COALESCE(x.holding, 0)::int AS holding,
        COALESCE(sqlc.narg(approved)::int, g.approved_replica_count) AS approved,
        COALESCE(sqlc.narg(revision)::uuid, (o.observed->>'approved_revision_id')::uuid, g.target_revision_id, g.current_revision_id) AS revision_id,
        COALESCE(sqlc.narg(device_memory)::bigint, (o.observed->>'approved_device_memory')::bigint, 0) AS device_memory,
        COALESCE(sqlc.narg(surge)::int, (o.observed->>'approved_surge')::int, 0) AS surge,
        g.current_revision_id,
        COALESCE(sqlc.narg(previous_revision)::uuid, (o.observed->'previous'->>'revision_id')::uuid) AS previous_id,
        COALESCE(sqlc.narg(previous_replicas)::int, (o.observed->'previous'->>'replicas')::int, 0) AS previous_replicas,
        COALESCE(sqlc.narg(previous_memory)::bigint, (o.observed->'previous'->>'device_memory')::bigint, 0) AS previous_memory
    FROM held h
    JOIN replica_groups g ON g.id = h.id
    JOIN deployments d ON d.id = g.deployment_id
    LEFT JOIN sessions_of x ON x.id = g.id
    LEFT JOIN runtime_objects o ON o.external_kind = 'replica_group_runtime' AND o.external_id = g.id::text
    WHERE (sqlc.narg(only_group)::uuid IS NULL OR g.id = sqlc.narg(only_group)::uuid)
        AND (sqlc.narg(except_group)::uuid IS NULL OR g.id <> sqlc.narg(except_group)::uuid)
        AND (sqlc.narg(owner_id)::uuid IS NULL OR d.owner_id = sqlc.narg(owner_id)::uuid)
        AND (sqlc.narg(project_id)::uuid IS NULL OR d.project_id = sqlc.narg(project_id)::uuid)
        AND (sqlc.narg(domain_id)::uuid IS NULL OR d.domain_id = sqlc.narg(domain_id)::uuid)
        AND (sqlc.narg(resource_group_id)::uuid IS NULL OR d.resource_group_id = sqlc.narg(resource_group_id)::uuid)
),
-- While its sessions are replaced, a group holds its number less what they hold. The sessions
-- take the places of the revision being replaced; the surge of the new one is beside them.
scoped AS (
    SELECT s.id, s.owner_id, s.project_id, s.domain_id, s.resource_group_id, s.migrating,
        GREATEST(s.approved - s.holding, 0)::int AS approved,
        s.revision_id, s.device_memory, s.surge, s.current_revision_id, s.previous_id, s.previous_memory,
        GREATEST(s.previous_replicas - s.holding, 0)::int AS previous_replicas
    FROM stored s
),
-- While its sessions are replaced, the replicas of the environment take the places the sessions
-- leave and are not counted beside them. Those of another revision than the approved one are
-- seated in these places and hold what their revision asks; no more than the places count.
running AS (
    SELECT r.id, s.id AS group_id, r.revision_id, r.state, s.migrating AS seated,
        EXISTS (SELECT 1 FROM resource_allocations al WHERE al.replica_id = r.id AND al.freed_at IS NULL) AS recorded
    FROM scoped s
    CROSS JOIN LATERAL (
        SELECT e.id, e.revision_id, e.state FROM replicas e
        WHERE e.replica_group_id = s.id AND e.runtime_id IS NOT NULL AND e.state <> 'terminated'
            AND (NOT s.migrating OR e.revision_id IS DISTINCT FROM s.revision_id)
        ORDER BY e.id
        LIMIT CASE WHEN s.migrating THEN s.approved END
    ) r
),
-- The place the session being placed takes, which is added beside what the group holds.
taken_places AS (
    SELECT s.id, CASE WHEN s.id = sqlc.narg(placing_group)::uuid AND s.migrating
        AND s.approved > (SELECT count(*) FROM running n WHERE n.group_id = s.id AND n.seated)
            -- Those of the approved revision fill places too, which running does not list.
            + (SELECT count(*) FROM replicas e WHERE e.replica_group_id = s.id AND e.runtime_id IS NOT NULL
                AND e.state <> 'terminated' AND e.revision_id IS NOT DISTINCT FROM s.revision_id)
        THEN 1 ELSE 0 END AS taken
    FROM scoped s
),
-- The revisions being replaced: the current one the approved one takes the place of, and any
-- other one with a replica that may still be scaled.
replacing AS (
    SELECT s.id AS group_id, s.previous_id AS revision_id FROM scoped s
    WHERE s.previous_id = s.current_revision_id AND s.previous_id IS DISTINCT FROM s.revision_id
    UNION
    SELECT n.group_id, n.revision_id FROM running n
    JOIN scoped s ON s.id = n.group_id
    WHERE NOT n.seated AND n.state IN ('creating', 'running') AND n.revision_id IS DISTINCT FROM s.revision_id
),
-- The revisions each group counts, listed first so that each is read by its id.
counted AS (
    SELECT id AS group_id, revision_id FROM scoped
    UNION
    SELECT group_id, revision_id FROM running
    UNION
    SELECT group_id, revision_id FROM replacing
),
-- What one replica of a revision asks. Whole devices ask their memory, as the group was approved
-- with it, in place of the cuda.mem of the revision.
asks AS (
    SELECT s.id AS group_id, v.id AS revision_id, x.slot_id, x.quantity
    FROM counted c
    JOIN scoped s ON s.id = c.group_id
    JOIN deployment_revisions v ON v.id = c.revision_id
    CROSS JOIN LATERAL (
        SELECT rs.resource_slot_type_id AS slot_id, rs.quantity
        FROM deployment_revision_resource_slots rs
        JOIN resource_slot_types t ON t.id = rs.resource_slot_type_id
        WHERE rs.deployment_revision_id = v.id AND NOT (v.cuda_devices > 0 AND t.slot_name = 'cuda.mem')
        UNION ALL
        SELECT t.id, v.cuda_devices::numeric
            * CASE WHEN v.id = s.previous_id AND v.id <> s.revision_id AND s.previous_memory > 0 THEN s.previous_memory ELSE s.device_memory END
        FROM resource_slot_types t
        WHERE t.slot_name = 'cuda.mem' AND v.cuda_devices > 0
    ) x
)
SELECT s.id, s.owner_id, s.project_id, s.domain_id,
    COALESCE(s.resource_group_id, '00000000-0000-0000-0000-000000000000')::uuid AS resource_group_id,
    GREATEST(s.approved - h.taken, (SELECT count(*) FROM running n WHERE n.group_id = s.id), (
        SELECT GREATEST(max(CASE WHEN o.revision_id = s.previous_id AND s.previous_id = s.current_revision_id THEN s.previous_replicas ELSE 0 END) - h.taken, (
            SELECT count(*) FROM running n WHERE n.group_id = s.id AND NOT n.seated AND n.revision_id IS DISTINCT FROM s.revision_id
        ), s.approved - s.surge - h.taken) + s.surge
        FROM replacing o WHERE o.group_id = s.id
        HAVING count(*) > 0
    ))::int AS replicas,
    COALESCE(x.slot_id, '00000000-0000-0000-0000-000000000000')::uuid AS slot_id,
    COALESCE(t.slot_name, '')::text AS slot_name,
    trim_scale(COALESCE(x.quantity, 0))::text AS quantity
FROM scoped s
JOIN taken_places h ON h.id = s.id
LEFT JOIN LATERAL (
    SELECT p.slot_id, GREATEST(
        sum(p.approved), sum(p.observed),
        CASE WHEN EXISTS (SELECT 1 FROM replacing o WHERE o.group_id = s.id)
            THEN GREATEST(max(p.previous_approved), sum(p.previous_observed)) + sum(p.surge)
        END,
        CASE WHEN EXISTS (SELECT 1 FROM running n WHERE n.group_id = s.id AND n.seated) THEN sum(p.seated) END
    ) AS quantity
    FROM (
        SELECT k.slot_id, k.quantity * (s.approved - h.taken) AS approved, 0::numeric AS observed,
            0::numeric AS previous_approved, 0::numeric AS previous_observed,
            k.quantity * s.surge AS surge,
            k.quantity * (s.approved - h.taken - (SELECT count(*) FROM running n WHERE n.group_id = s.id AND n.seated)) AS seated
        FROM asks k
        WHERE k.group_id = s.id AND k.revision_id = s.revision_id
        UNION ALL
        SELECT k.slot_id, 0, 0, k.quantity * GREATEST(GREATEST(
            CASE WHEN o.revision_id = s.previous_id AND s.previous_id = s.current_revision_id THEN s.previous_replicas ELSE 0 END,
            s.approved - s.surge) - h.taken, 0), 0, 0, 0
        FROM replacing o
        JOIN asks k ON k.group_id = o.group_id AND k.revision_id = o.revision_id
        WHERE o.group_id = s.id
        -- A replica holds what is recorded for it, else what its revision asks.
        UNION ALL
        SELECT al.resource_slot_type_id, 0, CASE WHEN n.seated THEN 0 ELSE COALESCE(al.used, al.requested) END, 0,
            CASE WHEN NOT n.seated AND n.revision_id IS DISTINCT FROM s.revision_id THEN COALESCE(al.used, al.requested) ELSE 0 END, 0,
            CASE WHEN n.seated THEN COALESCE(al.used, al.requested) ELSE 0 END
        FROM running n
        JOIN resource_allocations al ON al.replica_id = n.id AND al.freed_at IS NULL
        WHERE n.group_id = s.id
        UNION ALL
        SELECT k.slot_id, 0, CASE WHEN n.seated THEN 0 ELSE k.quantity END, 0,
            CASE WHEN NOT n.seated AND n.revision_id IS DISTINCT FROM s.revision_id THEN k.quantity ELSE 0 END, 0,
            CASE WHEN n.seated THEN k.quantity ELSE 0 END
        FROM running n
        JOIN asks k ON k.group_id = n.group_id AND k.revision_id = n.revision_id
        WHERE n.group_id = s.id AND NOT n.recorded
    ) p
    GROUP BY p.slot_id
) x ON true
LEFT JOIN resource_slot_types t ON t.id = x.slot_id
ORDER BY s.id, t.slot_name;
