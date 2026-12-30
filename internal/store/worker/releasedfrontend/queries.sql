-- name: ListReleasedFrontends :many
-- The ingress frontends that are releasing for grace or longer, with the execution environment of
-- the resource group of their session or deployment. The one tried longest ago comes first.
SELECT f.id, rg.execution_environment_id
FROM ingress_frontends f
JOIN ingress_backends b ON b.id = f.ingress_backend_id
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
