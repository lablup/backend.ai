-- The permission graph rows of the storage groups and the storage volumes. A storage group has
-- its node from the migration 0041 and from its create; a volume has none until now. A volume
-- is created in the global scope and in the scope of its storage group, as a store create
-- writes it, and a storage group the assignments name is shared READ with the user, the project
-- or the domain that holds the assignment, as a replace of the assignments writes it.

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

-- A user, a project and a domain read the storage groups its assignments name.
CREATE TEMPORARY TABLE pg_temp.storage_group_read (
    scope_type text NOT NULL,
    scope_id uuid NOT NULL,
    storage_group_id uuid NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.storage_group_read (scope_type, scope_id, storage_group_id)
SELECT 'user', user_id, storage_group_id FROM public.user_storage_group_assignments
UNION SELECT 'project', project_id, storage_group_id FROM public.project_storage_group_assignments
UNION SELECT 'domain', domain_id, storage_group_id FROM public.domain_storage_group_assignments;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT scope_node.id, group_node.id, true
FROM pg_temp.storage_group_read r
JOIN public.virtual_entities scope_node ON scope_node.entity_type = r.scope_type AND scope_node.entity_id = r.scope_id
JOIN public.virtual_entities group_node ON group_node.entity_type = 'storage_group' AND group_node.entity_id = r.storage_group_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT m.id, 1, true
FROM pg_temp.storage_group_read r
JOIN public.virtual_entities scope_node ON scope_node.entity_type = r.scope_type AND scope_node.entity_id = r.scope_id
JOIN public.virtual_entities group_node ON group_node.entity_type = 'storage_group' AND group_node.entity_id = r.storage_group_id
JOIN public.entity_memberships m ON m.virtual_entity_id = scope_node.id AND m.member_entity_id = group_node.id AND m.capped
ON CONFLICT (membership_id, permission) DO NOTHING;
