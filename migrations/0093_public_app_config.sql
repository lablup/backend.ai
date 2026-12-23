-- The app config definition publicConfig, for the WebUI settings every domain shares, and its
-- allow list item of the public scope with rank 100. The item comes here and not only with
-- `manager seed apply`, so a system administrator of a server that does not run the seed again
-- can save the value. Each row has the node and the edges a row created through the API has: the
-- node, the self own and govern rows, and the global scope. A row that exists keeps its values.

-- +goose Up

INSERT INTO public.app_config_definitions (name)
VALUES ('publicConfig')
ON CONFLICT DO NOTHING;

INSERT INTO public.app_config_allow_list (definition_id, scope_type, rank)
SELECT id, 'public', 100
FROM public.app_config_definitions
WHERE name = 'publicConfig'
ON CONFLICT DO NOTHING;

CREATE TEMPORARY TABLE pg_temp.public_config_nodes ON COMMIT DROP AS
SELECT 'app_config_definition'::text AS entity_type, id AS entity_id
FROM public.app_config_definitions
WHERE name = 'publicConfig'
UNION ALL
SELECT 'app_config_allow_list', a.id
FROM public.app_config_allow_list a
JOIN public.app_config_definitions d ON d.id = a.definition_id
WHERE d.name = 'publicConfig' AND a.scope_type = 'public';

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT entity_type, entity_id FROM pg_temp.public_config_nodes
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.public_config_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.public_config_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.public_config_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.public_config_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
ON CONFLICT DO NOTHING;
