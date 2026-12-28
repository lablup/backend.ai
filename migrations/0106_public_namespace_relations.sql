-- +goose Up
-- A public container registry namespace (`is_global`) is connected to the `public` scope: the
-- scope governs the namespace under READ (permission_cap 1), and the images are read through
-- the namespace that owns them (BEP-1077). The other rows of the `public` scope on a namespace
-- or an image are removed: main wrote an own and an uncapped govern row for each, and a change
-- of `is_global` left them.

CREATE TEMPORARY TABLE public_scope_node ON COMMIT DROP AS
SELECT v.id
FROM public.virtual_entities v
JOIN public.global_entities ge ON ge.id = v.entity_id
WHERE v.entity_type = 'global' AND ge.name = 'public';

-- The rows of an image of a public namespace stay where the namespace does not own the image,
-- so no public image loses its read.
CREATE TEMPORARY TABLE public_removed_node ON COMMIT DROP AS
SELECT v.id
FROM public.virtual_entities v
WHERE v.entity_type = 'container_registry_namespace'
UNION ALL
SELECT v.id
FROM public.virtual_entities v
JOIN public.images i ON i.id = v.entity_id
JOIN public.container_registry_namespaces n ON n.id = i.namespace_id
WHERE v.entity_type = 'image'
    AND (NOT n.is_global OR EXISTS (
        SELECT 1
        FROM public.entity_memberships m
        JOIN public.virtual_entities nv ON nv.id = m.virtual_entity_id
        WHERE m.member_entity_id = v.id
            AND nv.entity_type = 'container_registry_namespace' AND nv.entity_id = n.id));

DELETE FROM public.entity_memberships
WHERE virtual_entity_id IN (SELECT id FROM public_scope_node)
    AND member_entity_id IN (SELECT id FROM public_removed_node);

DELETE FROM public.scope_bindings
WHERE scope_entity_id IN (SELECT id FROM public_scope_node)
    AND virtual_entity_id IN (SELECT id FROM public_removed_node);

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT v.id, p.id, 1
FROM public.container_registry_namespaces n
JOIN public.virtual_entities v ON v.entity_type = 'container_registry_namespace' AND v.entity_id = n.id
CROSS JOIN public_scope_node p
WHERE n.is_global
ON CONFLICT DO NOTHING;
