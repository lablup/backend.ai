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

-- name: AddressSource :many
-- What one frontend of a deployment or a session is written from, in the resource group of its
-- target. has_ingress_gateway is false when the cluster of the target has
-- no ingress gateway of the group. ext_authz_applied is whether the Gateway the ingress gateway has now has its
-- settings applied. The previous_ columns are the same of the previous address. previous_subdomain
-- is empty with none and with one that was never applied: the url is written by an applied record
-- alone, so a frontend with none has had no address open.
SELECT f.state, f.subdomain, f.port, b.id::uuid AS backend_id, b.entity_id::uuid AS target_id,
    (g.purpose = 'authenticated')::boolean AS authenticated, COALESCE(g.wildcard_domain, '')::text AS domain,
    rg.execution_environment_id, (i.id IS NOT NULL)::boolean AS has_ingress_gateway,
    COALESCE(i.gateway_namespace, '')::text AS gateway_namespace, COALESCE(i.gateway_name, '')::text AS gateway_name,
    EXISTS (
        SELECT 1 FROM ingress_gateway_auths a
        WHERE a.execution_environment_id = i.execution_environment_id AND a.gateway_namespace = i.gateway_namespace
            AND a.gateway_name = i.gateway_name AND a.ingress_gateway_id = i.id AND a.state = 'applied' AND a.unused_since IS NULL
    )::boolean AS ext_authz_applied,
    (CASE WHEN f.url IS NULL THEN '' ELSE COALESCE(f.previous_subdomain, '') END)::text AS previous_subdomain, COALESCE(f.previous_port, 0)::integer AS previous_port,
    COALESCE(pg.purpose = 'authenticated', false)::boolean AS previous_authenticated,
    COALESCE(pg.wildcard_domain, '')::text AS previous_domain, (pi.id IS NOT NULL)::boolean AS previous_has_ingress_gateway,
    COALESCE(pi.gateway_namespace, '')::text AS previous_gateway_namespace,
    COALESCE(pi.gateway_name, '')::text AS previous_gateway_name,
    EXISTS (
        SELECT 1 FROM ingress_gateway_auths a
        WHERE a.execution_environment_id = pi.execution_environment_id AND a.gateway_namespace = pi.gateway_namespace
            AND a.gateway_name = pi.gateway_name AND a.ingress_gateway_id = pi.id AND a.state = 'applied' AND a.unused_since IS NULL
    )::boolean AS previous_ext_authz_applied
FROM ingress_frontends f
JOIN ingress_backends b ON b.ingress_id = f.ingress_id
JOIN ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
LEFT JOIN deployments d ON b.entity_type = 'deployment' AND d.id = b.entity_id
LEFT JOIN sessions s ON b.entity_type = 'session' AND s.id = b.entity_id
JOIN resource_groups rg ON rg.id = COALESCE(d.resource_group_id, s.resource_group_id)
LEFT JOIN ingress_gateways i ON i.ingress_gateway_group_id = f.ingress_gateway_group_id
    AND i.execution_environment_id = rg.execution_environment_id AND i.kind = 'kubernetes'
LEFT JOIN ingress_gateway_groups pg ON pg.id = f.previous_ingress_gateway_group_id
LEFT JOIN ingress_gateways pi ON pi.ingress_gateway_group_id = f.previous_ingress_gateway_group_id
    AND pi.execution_environment_id = rg.execution_environment_id AND pi.kind = 'kubernetes'
WHERE f.id = @id::uuid AND f.state <> 'releasing';
