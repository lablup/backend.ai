-- name: ListReleasedFrontends :many
-- The ingress frontends that are releasing for grace or longer, with the execution environment of
-- the resource group of their session or deployment. The one tried longest ago comes first.
SELECT f.id, rg.execution_environment_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
LEFT JOIN deployments d ON b.entity_type = 'deployment' AND d.id = b.entity_id
LEFT JOIN sessions s ON b.entity_type = 'session' AND s.id = b.entity_id
LEFT JOIN resource_groups rg ON rg.id = COALESCE(d.resource_group_id, s.resource_group_id)
WHERE f.state = 'releasing' AND f.changed_at <= now() - @grace::interval
ORDER BY f.updated_at, f.id
LIMIT @lim;

-- name: DeferReleasedFrontend :exec
UPDATE ingress_frontends
SET updated_at = now()
WHERE id = @id AND state = 'releasing';

-- name: ListEndedGroups :many
-- The replica groups whose Service is not recorded as deleted: the terminating and terminated
-- ones no route sends to, and the purged ones. A route may send to a group while a frontend of
-- its deployment is not applied, or has any frontend once the deployment is to be terminated. The
-- one never tried comes first, then the one tried longest ago.
SELECT e.id, e.execution_environment_id
FROM (
    SELECT g.id, rg.execution_environment_id, o.observed_at
    FROM replica_groups g
    JOIN deployments d ON d.id = g.deployment_id
    LEFT JOIN resource_groups rg ON rg.id = d.resource_group_id
    LEFT JOIN runtime_objects o ON o.external_kind = @kind::text AND o.external_id = g.id::text
    WHERE g.state IN ('terminating', 'terminated') AND g.state_changed_at <= now() - @grace::interval
        AND o.observed_state IS DISTINCT FROM @deleted::text
        AND NOT EXISTS (
            SELECT 1
            FROM ingress_backends b
            JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
            WHERE b.entity_type = 'deployment' AND b.entity_id = d.id
                AND (f.state <> 'applied' OR d.desired_state = 'terminated')
        )
    UNION ALL
    SELECT o.target_id, (o.observed->>'execution_environment_id')::uuid, o.observed_at
    FROM runtime_objects o
    WHERE o.external_kind = @kind::text AND o.observed_state IS DISTINCT FROM @deleted::text
        AND NOT EXISTS (SELECT 1 FROM replica_groups g WHERE g.id = o.target_id)
) e
ORDER BY e.observed_at NULLS FIRST, e.id
LIMIT @lim;

-- name: LockServiceGroup :many
-- Holds off a purge of the group until the record of its Service is committed. No row is a purged
-- group.
SELECT g.id
FROM replica_groups g
WHERE g.id = @id
FOR KEY SHARE;

-- name: DeleteLostServiceRecords :exec
-- The records of purged groups whose execution environment is deleted: there is no cluster to ask.
DELETE FROM runtime_objects o
WHERE o.external_kind = @kind::text AND o.observed->>'execution_environment_id' IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM execution_environments e WHERE e.id = (o.observed->>'execution_environment_id')::uuid)
    AND NOT EXISTS (SELECT 1 FROM replica_groups g WHERE g.id = o.target_id);

-- name: ListEndedSessionServices :many
-- The sessions finished for grace or longer that have a Service registered and no ingress
-- frontend left, so that no route sends to it. A finished session is not started again and gets no
-- frontend. The one never tried comes first, then the one tried longest ago.
SELECT s.id, rg.execution_environment_id
FROM runtime_objects o
JOIN sessions s ON s.id = o.target_id
LEFT JOIN resource_groups rg ON rg.id = s.resource_group_id
WHERE o.external_kind = @kind::text AND s.state IN ('terminated', 'cancelled') AND s.terminated_at <= now() - @grace::interval
    AND NOT EXISTS (
        SELECT 1
        FROM ingress_backends b
        JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'session' AND b.entity_id = s.id
    )
ORDER BY o.observed_at NULLS FIRST, s.id
LIMIT @lim;
