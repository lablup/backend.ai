-- A session of v2 needs its resource group assigned to the project and to the domain of the
-- project, while main took either of them or a keypair of the user. So a resource group of a
-- domain is assigned to every project of the domain, and one of a project to the domain of the
-- project. Each new relation gets the permission graph rows a link through the API gives it. A
-- deleted project, or one whose purge is requested, is left out of both. The relations that
-- exist are kept as they are.
--
-- The projects take the domain relations before the domains take those of the projects: in the
-- other order a resource group of one project would open to every project of its domain. For the
-- same reason the statements of this file must not run a second time.

-- +goose Up

CREATE TEMPORARY TABLE pg_temp.added_resource_group_relations (
    entity_type text NOT NULL,
    entity_id uuid NOT NULL,
    resource_group_id uuid NOT NULL
) ON COMMIT DROP;

-- 1. The projects of a domain take its resource groups.
WITH added AS (
    INSERT INTO public.project_resource_group_relations (project_id, resource_group_id)
    SELECT p.id, d.resource_group_id
    FROM public.domain_resource_group_relations d
    JOIN public.projects p ON p.domain_id = d.domain_id
    WHERE p.state = 'ready' AND p.desired_state IS NULL
    ON CONFLICT DO NOTHING
    RETURNING project_id, resource_group_id)
INSERT INTO pg_temp.added_resource_group_relations (entity_type, entity_id, resource_group_id)
SELECT 'project', project_id, resource_group_id FROM added;

-- 2. The domain of a project takes the resource groups of the project.
WITH added AS (
    INSERT INTO public.domain_resource_group_relations (domain_id, resource_group_id)
    SELECT DISTINCT p.domain_id, r.resource_group_id
    FROM public.project_resource_group_relations r
    JOIN public.projects p ON p.id = r.project_id
    WHERE p.state = 'ready' AND p.desired_state IS NULL
    ON CONFLICT DO NOTHING
    RETURNING domain_id, resource_group_id)
INSERT INTO pg_temp.added_resource_group_relations (entity_type, entity_id, resource_group_id)
SELECT 'domain', domain_id, resource_group_id FROM added;

-- 3. The domain or the project governs the resource group under READ, and holds READ of it.
CREATE TEMPORARY TABLE pg_temp.added_resource_group_nodes ON COMMIT DROP AS
SELECT gn.id AS group_node, sn.id AS holder_node
FROM pg_temp.added_resource_group_relations r
JOIN public.virtual_entities gn ON gn.entity_type = 'resource_group' AND gn.entity_id = r.resource_group_id
JOIN public.virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT group_node, holder_node, 1 FROM pg_temp.added_resource_group_nodes
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT group_node, holder_node, true FROM pg_temp.added_resource_group_nodes
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT m.id, 1, true
FROM pg_temp.added_resource_group_nodes n
JOIN public.entity_memberships m ON m.virtual_entity_id = n.group_node AND m.member_entity_id = n.holder_node AND m.capped
ON CONFLICT (membership_id, permission) DO UPDATE SET all_fields = true;

-- +goose StatementBegin
DO $$
DECLARE
    projects bigint;
    domains bigint;
    left_out bigint;
BEGIN
    SELECT pg_catalog.count(*) FILTER (WHERE entity_type = 'project'), pg_catalog.count(*) FILTER (WHERE entity_type = 'domain')
    INTO projects, domains
    FROM pg_temp.added_resource_group_relations;
    IF projects + domains > 0 THEN
        RAISE NOTICE '% resource group relations of projects and % of domains were added', projects, domains;
    END IF;
    -- The domain relations of before the run are those step 2 did not add.
    SELECT pg_catalog.count(*) INTO left_out
    FROM public.projects p
    WHERE (p.state <> 'ready' OR p.desired_state IS NOT NULL)
        AND EXISTS (
            SELECT 1 FROM public.domain_resource_group_relations d
            WHERE d.domain_id = p.domain_id
                AND NOT EXISTS (
                    SELECT 1 FROM pg_temp.added_resource_group_relations a
                    WHERE a.entity_type = 'domain' AND a.entity_id = d.domain_id AND a.resource_group_id = d.resource_group_id));
    IF left_out > 0 THEN
        RAISE NOTICE '% deleted or purge requested projects did not take the resource groups of their domain', left_out;
    END IF;
END
$$;
-- +goose StatementEnd
