-- A new install has no resource policy and no storage policy, so a user or a project made with no
-- policy names no default and the insert stops on NOT NULL. A policy named `default` with no limit
-- takes the mark of the user default and of the project default when no policy has it. A policy
-- of either table that has no node gets the node, the self edges and the edges of the global
-- node, as a policy created in the global scope has. A policy that has a mark stays as it is, so
-- a second run changes nothing.

-- +goose Up

-- A policy named default that exists without the mark takes it: the count goes in a NOTICE.
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.resource_policies p
    WHERE p.name = 'default' AND NOT (p.is_user_default AND p.is_project_default)
      AND (NOT EXISTS (SELECT 1 FROM public.resource_policies WHERE is_user_default)
           OR NOT EXISTS (SELECT 1 FROM public.resource_policies WHERE is_project_default));
    IF n > 0 THEN
        RAISE NOTICE 'the resource policy default exists without a default mark and takes the mark that no policy has';
    END IF;
    SELECT count(*) INTO n FROM public.storage_policies p
    WHERE p.name = 'default' AND NOT (p.is_user_default AND p.is_project_default)
      AND (NOT EXISTS (SELECT 1 FROM public.storage_policies WHERE is_user_default)
           OR NOT EXISTS (SELECT 1 FROM public.storage_policies WHERE is_project_default));
    IF n > 0 THEN
        RAISE NOTICE 'the storage policy default exists without a default mark and takes the mark that no policy has';
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.resource_policies (name, default_for_unspecified, is_user_default, is_project_default)
SELECT 'default', 'UNLIMITED',
       NOT EXISTS (SELECT 1 FROM public.resource_policies WHERE is_user_default),
       NOT EXISTS (SELECT 1 FROM public.resource_policies WHERE is_project_default)
WHERE NOT EXISTS (SELECT 1 FROM public.resource_policies WHERE is_user_default)
   OR NOT EXISTS (SELECT 1 FROM public.resource_policies WHERE is_project_default)
ON CONFLICT (name) DO UPDATE
SET is_user_default = public.resource_policies.is_user_default OR EXCLUDED.is_user_default,
    is_project_default = public.resource_policies.is_project_default OR EXCLUDED.is_project_default,
    updated_at = now();

INSERT INTO public.storage_policies (name, permissions, is_user_default, is_project_default)
SELECT 'default',
       ARRAY['create-vfolder', 'modify-vfolder', 'delete-vfolder', 'mount-in-session', 'upload-file', 'download-file', 'invite-others', 'set-user-specific-permission']::character varying[],
       NOT EXISTS (SELECT 1 FROM public.storage_policies WHERE is_user_default),
       NOT EXISTS (SELECT 1 FROM public.storage_policies WHERE is_project_default)
WHERE NOT EXISTS (SELECT 1 FROM public.storage_policies WHERE is_user_default)
   OR NOT EXISTS (SELECT 1 FROM public.storage_policies WHERE is_project_default)
ON CONFLICT (name) DO UPDATE
SET is_user_default = public.storage_policies.is_user_default OR EXCLUDED.is_user_default,
    is_project_default = public.storage_policies.is_project_default OR EXCLUDED.is_project_default,
    updated_at = now();

-- The policies that have no node are the ones the inserts made.
CREATE TEMPORARY TABLE pg_temp.new_policy (
    entity_type text NOT NULL,
    entity_id uuid NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.new_policy (entity_type, entity_id)
SELECT 'resource_policy', p.id
FROM public.resource_policies p
WHERE NOT EXISTS (SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = 'resource_policy' AND v.entity_id = p.id)
UNION ALL
SELECT 'storage_policy', p.id
FROM public.storage_policies p
WHERE NOT EXISTS (SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = 'storage_policy' AND v.entity_id = p.id);

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT entity_type, entity_id FROM pg_temp.new_policy
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM pg_temp.new_policy n
JOIN public.virtual_entities ve ON ve.entity_type = n.entity_type AND ve.entity_id = n.entity_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM pg_temp.new_policy n
JOIN public.virtual_entities ve ON ve.entity_type = n.entity_type AND ve.entity_id = n.entity_id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM pg_temp.new_policy n
JOIN public.virtual_entities ve ON ve.entity_type = n.entity_type AND ve.entity_id = n.entity_id
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM pg_temp.new_policy n
JOIN public.virtual_entities ve ON ve.entity_type = n.entity_type AND ve.entity_id = n.entity_id
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
ON CONFLICT DO NOTHING;
