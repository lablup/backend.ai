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
SELECT e.id, e.execution_environment_id, e.purged
FROM (
    SELECT g.id, rg.execution_environment_id, false AS purged, o.observed_at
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
    SELECT o.target_id, (o.observed->>'execution_environment_id')::uuid, true, o.observed_at
    FROM runtime_objects o
    WHERE o.external_kind = @kind::text AND o.observed_state IS DISTINCT FROM @deleted::text
        AND NOT EXISTS (SELECT 1 FROM replica_groups g WHERE g.id = o.target_id)
) e
ORDER BY e.observed_at NULLS FIRST, e.id
LIMIT @lim;
