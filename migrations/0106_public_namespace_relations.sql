-- +goose Up
-- A public container registry namespace (`is_global`) is connected to the `public` scope: the
-- scope governs the namespace under READ (permission_cap 1), and the images are read through
-- the namespace that owns them (BEP-1077). Every namespace and then every image gets the rows of
-- a new one first where they are missing: the node, the self rows and the own and govern rows of
-- what it is created in (the `global` scope, the namespace of the image). Then the other rows of the
-- `public` scope on a namespace or an image are removed: main wrote an own and an uncapped
-- govern row for each, and a change of `is_global` left them.

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'container_registry_namespace', id FROM public.container_registry_namespaces
ON CONFLICT (entity_type, entity_id) DO NOTHING;

CREATE TEMPORARY TABLE pg_temp.namespace_holder_nodes ON COMMIT DROP AS
SELECT v.id AS namespace_node, v.id AS holder_node
FROM public.container_registry_namespaces n
JOIN public.virtual_entities v ON v.entity_type = 'container_registry_namespace' AND v.entity_id = n.id
UNION ALL
SELECT v.id, g.id
FROM public.container_registry_namespaces n
JOIN public.virtual_entities v ON v.entity_type = 'container_registry_namespace' AND v.entity_id = n.id
CROSS JOIN (
    SELECT gv.id
    FROM public.virtual_entities gv
    JOIN public.global_entities ge ON ge.id = gv.entity_id
    WHERE gv.entity_type = 'global' AND ge.name = 'global') g;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT holder_node, namespace_node, false FROM pg_temp.namespace_holder_nodes
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT namespace_node, holder_node, NULL FROM pg_temp.namespace_holder_nodes
ON CONFLICT DO NOTHING;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'image', id FROM public.images
ON CONFLICT (entity_type, entity_id) DO NOTHING;

CREATE TEMPORARY TABLE pg_temp.image_holder_nodes ON COMMIT DROP AS
SELECT v.id AS image_node, v.id AS holder_node
FROM public.images i
JOIN public.virtual_entities v ON v.entity_type = 'image' AND v.entity_id = i.id
UNION ALL
SELECT v.id, nv.id
FROM public.images i
JOIN public.virtual_entities v ON v.entity_type = 'image' AND v.entity_id = i.id
JOIN public.virtual_entities nv ON nv.entity_type = 'container_registry_namespace' AND nv.entity_id = i.namespace_id;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT holder_node, image_node, false FROM pg_temp.image_holder_nodes
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT image_node, holder_node, NULL FROM pg_temp.image_holder_nodes
ON CONFLICT DO NOTHING;

CREATE TEMPORARY TABLE pg_temp.public_scope_node ON COMMIT DROP AS
SELECT v.id
FROM public.virtual_entities v
JOIN public.global_entities ge ON ge.id = v.entity_id
WHERE v.entity_type = 'global' AND ge.name = 'public';

-- +goose StatementBegin
DO $$
DECLARE
    owned bigint;
    governed bigint;
BEGIN
    DELETE FROM public.entity_memberships
    WHERE virtual_entity_id IN (SELECT id FROM pg_temp.public_scope_node)
        AND member_entity_id IN (
            SELECT id FROM public.virtual_entities WHERE entity_type IN ('container_registry_namespace', 'image'));
    GET DIAGNOSTICS owned = ROW_COUNT;

    DELETE FROM public.scope_bindings
    WHERE scope_entity_id IN (SELECT id FROM pg_temp.public_scope_node)
        AND virtual_entity_id IN (
            SELECT id FROM public.virtual_entities WHERE entity_type IN ('container_registry_namespace', 'image'));
    GET DIAGNOSTICS governed = ROW_COUNT;

    IF owned + governed > 0 THEN
        RAISE NOTICE 'removed % own and % govern rows of the public scope on namespaces and images', owned, governed;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT v.id, p.id, 1
FROM public.container_registry_namespaces n
JOIN public.virtual_entities v ON v.entity_type = 'container_registry_namespace' AND v.entity_id = n.id
CROSS JOIN pg_temp.public_scope_node p
WHERE n.is_global
ON CONFLICT DO NOTHING;
