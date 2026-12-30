-- BEP-1092: a new domain or project may use the default authenticated ingress group. A domain
-- or a project that may use no group gets the same: the relation row and, as a relation made
-- through the API, the scope governing the group under READ and the rows that share the group to
-- the domain or project with READ. One that may use any group keeps its relations.

-- +goose Up

CREATE TEMPORARY TABLE pg_temp.default_ingress_links ON COMMIT DROP AS
SELECT g.id AS ingress_group_id, e.entity_type, e.entity_id, gn.id AS group_node, sn.id AS holder_node
FROM public.ingress_groups g
JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = g.id
CROSS JOIN (
    SELECT 'domain'::character varying AS entity_type, id AS entity_id FROM public.domains
    UNION ALL
    SELECT 'project', id FROM public.projects) e
JOIN public.virtual_entities sn ON sn.entity_type = e.entity_type AND sn.entity_id = e.entity_id
WHERE g.is_default AND g.purpose = 'authenticated'
  AND NOT EXISTS (
    SELECT 1 FROM public.entity_ingress_group_relations r
    WHERE r.entity_type = e.entity_type AND r.entity_id = e.entity_id);

INSERT INTO public.entity_ingress_group_relations (ingress_group_id, entity_type, entity_id)
SELECT ingress_group_id, entity_type, entity_id FROM pg_temp.default_ingress_links;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT group_node, holder_node, 1 FROM pg_temp.default_ingress_links
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT group_node, holder_node, true FROM pg_temp.default_ingress_links
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT m.id, 1, true
FROM pg_temp.default_ingress_links l
JOIN public.entity_memberships m ON m.virtual_entity_id = l.group_node AND m.member_entity_id = l.holder_node AND m.capped
ON CONFLICT (membership_id, permission) DO NOTHING;

-- +goose StatementBegin
DO $$
DECLARE
    linked bigint;
BEGIN
    SELECT count(*) INTO linked FROM pg_temp.default_ingress_links;
    IF linked > 0 THEN
        RAISE NOTICE '% domains and projects that could use no ingress group may now use the default authenticated one', linked;
    END IF;
END
$$;
-- +goose StatementEnd
