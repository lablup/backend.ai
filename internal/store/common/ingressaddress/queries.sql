-- name: ListDeploymentFrontends :many
-- The ingress frontends of the deployments of ids. position is the place of the port of the
-- backend in the served revision, or in the target one when none is served.
SELECT b.entity_id::uuid AS deployment_id, f.id::uuid AS id, f.ingress_id::uuid AS ingress_id, b.port, p.position,
       (g.purpose = 'public')::boolean AS public, g.is_default,
       (f.state = 'releasing')::boolean AS releasing, f.url,
       (f.url IS NOT NULL AND COALESCE(pg.purpose = 'public', false))::boolean AS previous_public
FROM ingress_backends b
JOIN ingress_frontends f ON f.ingress_id = b.ingress_id
JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
LEFT JOIN ingress_gateway_groups pg ON pg.id = f.previous_ingress_gateway_group_id
JOIN deployments d ON d.id = b.entity_id
LEFT JOIN replica_groups rg ON rg.id = d.primary_replica_group_id
LEFT JOIN deployment_revision_ports p
    ON p.deployment_revision_id = COALESCE(rg.current_revision_id, d.target_revision_id) AND p.port = b.port
WHERE b.entity_type = 'deployment' AND b.entity_id = ANY(@ids::uuid[]);
