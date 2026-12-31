-- BEP-1092: an ingress is also in the scope of each ingress gateway its frontends use: a
-- kubernetes ingress gateway, in the execution environment of the resource group of its target, of
-- the current group of a frontend, or of its previous group while the frontend has a url. The
-- ingress gateway group takes no ingress.
--
-- Stop the manager and the worker: an old one changes a frontend or registers an ingress gateway
-- without the scopes. It stops when an ingress or an ingress gateway of a pair has no node.

-- +goose Up

CREATE TEMPORARY TABLE pg_temp.ingress_gateway_uses ON COMMIT DROP AS
SELECT DISTINCT i.id AS ingress_id, g.id AS ingress_gateway_id
FROM public.ingresses AS i
JOIN public.ingress_frontends AS f ON f.ingress_id = i.id
CROSS JOIN LATERAL (VALUES (f.ingress_gateway_group_id),
    (CASE WHEN f.url IS NOT NULL THEN f.previous_ingress_gateway_group_id END)) AS u(group_id)
LEFT JOIN public.deployments AS d ON i.entity_type = 'deployment' AND d.id = i.entity_id
LEFT JOIN public.sessions AS s ON i.entity_type = 'session' AND s.id = i.entity_id
JOIN public.resource_groups AS rg ON rg.id = COALESCE(d.resource_group_id, s.resource_group_id)
JOIN public.ingress_gateways AS g ON g.ingress_gateway_group_id = u.group_id
    AND g.execution_environment_id = rg.execution_environment_id AND g.kind = 'kubernetes';

-- +goose StatementBegin
DO $$
DECLARE
    broken text;
BEGIN
    SELECT pg_catalog.string_agg(u.ingress_id::text || ' ' || u.ingress_gateway_id::text, ', ' ORDER BY u.ingress_id, u.ingress_gateway_id)
    INTO broken
    FROM (
        SELECT x.ingress_id, x.ingress_gateway_id FROM pg_temp.ingress_gateway_uses AS x
        WHERE NOT EXISTS (SELECT 1 FROM public.virtual_entities AS v WHERE v.entity_type = 'ingress' AND v.entity_id = x.ingress_id)
            OR NOT EXISTS (SELECT 1 FROM public.virtual_entities AS v WHERE v.entity_type = 'ingress_gateway' AND v.entity_id = x.ingress_gateway_id)
        ORDER BY x.ingress_id, x.ingress_gateway_id
        LIMIT 20
    ) AS u;
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'ingresses and ingress gateways with no permission graph node: %', broken;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT gn.id, n.id, false
FROM pg_temp.ingress_gateway_uses AS u
JOIN public.virtual_entities AS n ON n.entity_type = 'ingress' AND n.entity_id = u.ingress_id
JOIN public.virtual_entities AS gn ON gn.entity_type = 'ingress_gateway' AND gn.entity_id = u.ingress_gateway_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT n.id, gn.id, NULL
FROM pg_temp.ingress_gateway_uses AS u
JOIN public.virtual_entities AS n ON n.entity_type = 'ingress' AND n.entity_id = u.ingress_id
JOIN public.virtual_entities AS gn ON gn.entity_type = 'ingress_gateway' AND gn.entity_id = u.ingress_gateway_id
ON CONFLICT DO NOTHING;
