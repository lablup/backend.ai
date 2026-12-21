-- The storage group of a volume owns and governs the volume. The node of a volume and its global
-- scope edges exist since 0024 and the node of a storage group since 0041; this migration adds
-- what a row made after them lacks, with ON CONFLICT DO NOTHING.

-- +goose Up

-- A storage group that has no node yet (a group made after 0041 by a path that wrote no node).
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'storage_group', id FROM public.storage_groups
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'storage_volume', id FROM public.storage_volumes
ON CONFLICT (entity_type, entity_id) DO NOTHING;

-- The self own and govern rows.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
WHERE ve.entity_type IN ('storage_group', 'storage_volume')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
WHERE ve.entity_type IN ('storage_group', 'storage_volume')
ON CONFLICT DO NOTHING;

-- The global scope owns and governs the groups and the volumes.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE ve.entity_type IN ('storage_group', 'storage_volume')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE ve.entity_type IN ('storage_group', 'storage_volume')
ON CONFLICT DO NOTHING;

-- The storage group of a volume owns and governs it.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT gn.id, vn.id, false
FROM public.storage_volumes v
JOIN public.virtual_entities vn ON vn.entity_type = 'storage_volume' AND vn.entity_id = v.id
JOIN public.virtual_entities gn ON gn.entity_type = 'storage_group' AND gn.entity_id = v.storage_group_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT vn.id, gn.id, NULL
FROM public.storage_volumes v
JOIN public.virtual_entities vn ON vn.entity_type = 'storage_volume' AND vn.entity_id = v.id
JOIN public.virtual_entities gn ON gn.entity_type = 'storage_group' AND gn.entity_id = v.storage_group_id
ON CONFLICT DO NOTHING;
