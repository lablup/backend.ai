-- +goose Up
INSERT INTO public.global_entities (name)
VALUES ('global'), ('public')
ON CONFLICT (name) DO NOTHING;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'global', ge.id
FROM public.global_entities ge
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, FALSE
FROM public.virtual_entities ve
WHERE ve.entity_type = 'global'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
WHERE ve.entity_type = 'global'
ON CONFLICT DO NOTHING;
