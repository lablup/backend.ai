-- The permission graph of the policies and the profiles. The three policy entity types of main
-- (keypair_resource_policy, user_resource_policy, project_resource_policy) become resource_policy
-- in the rows that name a type, the nodes of the old policies go, and the new entities get a node
-- (the node, the own edge to itself and the govern edge to itself, and the own and govern edges of the global node). A user, a project and a domain
-- may read the policy and the profile that it refers to: a capped own edge with the READ cap.
-- The labels, the fields and the shares of an old policy are copied to every policy that it became
-- (resource_policy_migration_map, which this file drops). A role that an old policy scopes moves
-- to the policy when it became one, else the migration stops.
-- audit_logs keeps the old names, it is a record of the past.

-- +goose Up

-- The permissions of the three types merge into one resource_policy row for each role and
-- operation: all_fields when one of them has it, and the union of the field paths.
CREATE TEMPORARY TABLE pg_temp.merged_permission (
    role_id uuid NOT NULL,
    permission smallint NOT NULL,
    all_fields boolean NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.merged_permission (role_id, permission, all_fields)
SELECT role_id, permission, bool_or(all_fields)
FROM public.permissions
WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
GROUP BY role_id, permission;

CREATE TEMPORARY TABLE pg_temp.merged_permission_field (
    role_id uuid NOT NULL,
    permission smallint NOT NULL,
    path text NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.merged_permission_field (role_id, permission, path)
SELECT DISTINCT p.role_id, p.permission, f.path
FROM public.permissions p
JOIN public.permission_fields f ON f.permission_id = p.id
WHERE p.entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy');

DELETE FROM public.permissions
WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy');

INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
SELECT m.role_id, 'resource_policy', m.permission, m.all_fields FROM pg_temp.merged_permission m
ON CONFLICT (role_id, entity_type, permission) DO UPDATE SET all_fields = public.permissions.all_fields OR EXCLUDED.all_fields;

-- The folder limits moved to the storage policy: a role that could read a policy of main reads the
-- storage policy too. The profiles are new and no role gets them here.
INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
SELECT m.role_id, 'storage_policy', m.permission, m.all_fields FROM pg_temp.merged_permission m
WHERE m.permission = 1
ON CONFLICT (role_id, entity_type, permission) DO UPDATE SET all_fields = public.permissions.all_fields OR EXCLUDED.all_fields;

INSERT INTO public.permission_fields (permission_id, path)
SELECT p.id, f.path
FROM pg_temp.merged_permission_field f
JOIN public.permissions p ON p.role_id = f.role_id AND p.entity_type = 'resource_policy' AND p.permission = f.permission
WHERE NOT p.all_fields
ON CONFLICT DO NOTHING;

INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
SELECT DISTINCT role_preset_id, 'resource_policy', permission
FROM public.role_permission_presets
WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
ON CONFLICT DO NOTHING;

INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
SELECT DISTINCT role_preset_id, 'storage_policy', permission
FROM public.role_permission_presets
WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy') AND permission = 1
ON CONFLICT DO NOTHING;

DELETE FROM public.role_permission_presets
WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy');

-- The nodes of the new entities.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'resource_policy', id FROM public.resource_policies
UNION ALL SELECT 'scheduling_profile', id FROM public.scheduling_profiles
UNION ALL SELECT 'session_profile', id FROM public.session_profiles
UNION ALL SELECT 'storage_policy', id FROM public.storage_policies
UNION ALL SELECT 'storage_profile', id FROM public.storage_profiles
UNION ALL SELECT 'storage_group', id FROM public.storage_groups
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
WHERE ve.entity_type IN ('resource_policy', 'scheduling_profile', 'session_profile', 'storage_policy', 'storage_profile', 'storage_group')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
WHERE ve.entity_type IN ('resource_policy', 'scheduling_profile', 'session_profile', 'storage_policy', 'storage_profile', 'storage_group')
ON CONFLICT DO NOTHING;

-- The new entities are created in the global scope, as the resource policies of main are: the
-- global node owns and governs them.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE ve.entity_type IN ('resource_policy', 'scheduling_profile', 'session_profile', 'storage_policy', 'storage_profile', 'storage_group')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE ve.entity_type IN ('resource_policy', 'scheduling_profile', 'session_profile', 'storage_policy', 'storage_profile', 'storage_group')
ON CONFLICT DO NOTHING;

-- The labels, the fields and the shares of an old policy go to every policy that it became. The
-- node of the new policy exists, so they are copied before the old node goes with its edges. What
-- cannot be copied is counted in a NOTICE: the rows of an old policy that became no policy, and the
-- labels of one key that fall on the same policy (the label of the keypair policy stays).
-- +goose StatementBegin
DO $$
DECLARE
    unmoved_labels bigint;
    unmoved_shares bigint;
    merged_labels bigint;
BEGIN
    SELECT count(*) INTO unmoved_labels FROM public.entity_labels l
    WHERE l.entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
      AND NOT EXISTS (SELECT 1 FROM public.resource_policy_migration_map m WHERE m.old_entity_type = l.entity_type AND m.old_entity_id = l.entity_id);
    SELECT count(*) INTO unmoved_shares FROM public.entity_shares sh
    WHERE (sh.target_entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
           AND NOT EXISTS (SELECT 1 FROM public.resource_policy_migration_map m WHERE m.old_entity_type = sh.target_entity_type AND m.old_entity_id = sh.target_entity_id))
       OR (sh.recipient_entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
           AND NOT EXISTS (SELECT 1 FROM public.resource_policy_migration_map m WHERE m.old_entity_type = sh.recipient_entity_type AND m.old_entity_id = sh.recipient_entity_id));
    SELECT COALESCE(sum(n - 1), 0) INTO merged_labels FROM (
        SELECT count(*) AS n FROM public.entity_labels l
        JOIN public.resource_policy_migration_map m ON m.old_entity_type = l.entity_type AND m.old_entity_id = l.entity_id
        GROUP BY m.resource_policy_id, l.key
    ) x;
    RAISE NOTICE 'labels and shares of old policies: % labels and % shares belong to a policy that became no resource policy and are dropped, % labels of the same key fell on one policy and the label of the keypair policy stays', unmoved_labels, unmoved_shares, merged_labels;
END
$$;
-- +goose StatementEnd

INSERT INTO public.entity_labels (entity_type, entity_id, key, value)
SELECT 'resource_policy', m.resource_policy_id, l.key, l.value
FROM public.entity_labels l
JOIN public.resource_policy_migration_map m ON m.old_entity_type = l.entity_type AND m.old_entity_id = l.entity_id
ORDER BY CASE l.entity_type WHEN 'keypair_resource_policy' THEN 0 WHEN 'user_resource_policy' THEN 1 ELSE 2 END
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id)
SELECT 'resource_policy', m.resource_policy_id::text, f.field_type, f.field_id
FROM public.entity_fields f
JOIN public.resource_policy_migration_map m ON m.old_entity_type = f.entity_type AND m.old_entity_id::text = f.entity_id
ON CONFLICT DO NOTHING;

-- An accepted share goes first, so a pending one on the same pair does not take its place.
INSERT INTO public.entity_shares (sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
                                  target_entity_type, target_entity_id, permission_cap, expires_at, status)
SELECT sh.sharer_user_id, sh.recipient_entity_type, sh.recipient_entity_id, sh.recipient_email,
       'resource_policy', m.resource_policy_id, sh.permission_cap, sh.expires_at, sh.status
FROM public.entity_shares sh
JOIN public.resource_policy_migration_map m ON m.old_entity_type = sh.target_entity_type AND m.old_entity_id = sh.target_entity_id
WHERE sh.target_entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
ORDER BY (sh.status = 'accepted') DESC
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_shares (sharer_user_id, recipient_entity_type, recipient_entity_id, recipient_email,
                                  target_entity_type, target_entity_id, permission_cap, expires_at, status)
SELECT sh.sharer_user_id, 'resource_policy', m.resource_policy_id, sh.recipient_email,
       sh.target_entity_type, sh.target_entity_id, sh.permission_cap, sh.expires_at, sh.status
FROM public.entity_shares sh
JOIN public.resource_policy_migration_map m ON m.old_entity_type = sh.recipient_entity_type AND m.old_entity_id = sh.recipient_entity_id
WHERE sh.recipient_entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
ORDER BY (sh.status = 'accepted') DESC
ON CONFLICT DO NOTHING;

-- The accepted shares to a new policy take the edge that accepting makes: a capped own edge from the
-- project that takes it (the personal project of a user) to the policy, with a cap row for each
-- operation of the share on every field. A share without a cap lends every operation. An edge that
-- the project owns stays as it is.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT DISTINCT land.id, policy_node.id, true
FROM public.entity_shares s
JOIN public.virtual_entities policy_node ON policy_node.entity_type = 'resource_policy' AND policy_node.entity_id = s.target_entity_id
CROSS JOIN LATERAL (
    SELECT COALESCE(
        CASE WHEN s.recipient_entity_type = 'user' THEN (
            SELECT v.id FROM public.projects p
            JOIN public.virtual_entities v ON v.entity_type = 'project' AND v.entity_id = p.id
            WHERE p.type = 'personal' AND p.creator_id = s.recipient_entity_id) END,
        (SELECT v.id FROM public.virtual_entities v WHERE v.entity_type = s.recipient_entity_type AND v.entity_id = s.recipient_entity_id)
    ) AS id
) land
WHERE s.target_entity_type = 'resource_policy' AND s.status = 'accepted' AND s.recipient_entity_type IS NOT NULL AND land.id IS NOT NULL
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT DISTINCT m.id, b.bit, true
FROM public.entity_shares s
JOIN public.virtual_entities policy_node ON policy_node.entity_type = 'resource_policy' AND policy_node.entity_id = s.target_entity_id
CROSS JOIN LATERAL (
    SELECT COALESCE(
        CASE WHEN s.recipient_entity_type = 'user' THEN (
            SELECT v.id FROM public.projects p
            JOIN public.virtual_entities v ON v.entity_type = 'project' AND v.entity_id = p.id
            WHERE p.type = 'personal' AND p.creator_id = s.recipient_entity_id) END,
        (SELECT v.id FROM public.virtual_entities v WHERE v.entity_type = s.recipient_entity_type AND v.entity_id = s.recipient_entity_id)
    ) AS id
) land
JOIN public.entity_memberships m ON m.virtual_entity_id = land.id AND m.member_entity_id = policy_node.id AND m.capped
CROSS JOIN LATERAL unnest(ARRAY[1, 2, 4, 8, 16]::smallint[]) AS b(bit)
WHERE s.target_entity_type = 'resource_policy' AND s.status = 'accepted' AND s.recipient_entity_type IS NOT NULL
  AND (COALESCE(s.permission_cap, 31) & b.bit) <> 0
ON CONFLICT (membership_id, permission) DO NOTHING;

DELETE FROM public.entity_labels WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy');
DELETE FROM public.entity_fields WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy');

-- A role that an old policy scopes moves to the policy it became. A role of a policy that became
-- more than one cannot move.
-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT r.scope_type, r.scope_id, r.name INTO bad
    FROM public.roles r
    WHERE r.scope_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
      AND (SELECT count(*) FROM public.resource_policy_migration_map m WHERE m.old_entity_type = r.scope_type AND m.old_entity_id = r.scope_id) <> 1
    ORDER BY r.scope_type, r.scope_id, r.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the role % is scoped to the % %, which became more than one resource policy or none: the role cannot move', bad.name, bad.scope_type, bad.scope_id;
    END IF;
END
$$;
-- +goose StatementEnd

UPDATE public.roles r
SET scope_type = 'resource_policy', scope_id = m.resource_policy_id
FROM public.resource_policy_migration_map m
WHERE r.scope_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy')
  AND m.old_entity_type = r.scope_type AND m.old_entity_id = r.scope_id;

-- The nodes of the old policies go with their edges.
DELETE FROM public.virtual_entities
WHERE entity_type IN ('keypair_resource_policy', 'user_resource_policy', 'project_resource_policy');

DROP TABLE public.resource_policy_migration_map;

-- A user, a project and a domain read the policy and the profile that it refers to.
CREATE TEMPORARY TABLE pg_temp.policy_read (
    scope_type text NOT NULL,
    scope_id uuid NOT NULL,
    entity_type text NOT NULL,
    entity_id uuid NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.policy_read (scope_type, scope_id, entity_type, entity_id)
SELECT DISTINCT s.scope_type, s.scope_id, s.entity_type, s.entity_id
FROM (
    SELECT 'user' AS scope_type, id AS scope_id, 'resource_policy' AS entity_type, resource_policy_id AS entity_id FROM public.users
    UNION ALL SELECT 'user', id, 'storage_policy', storage_policy_id FROM public.users
    UNION ALL SELECT 'user', id, 'storage_profile', storage_profile_id FROM public.users
    UNION ALL SELECT 'user', id, 'session_profile', session_profile_id FROM public.users
    UNION ALL SELECT 'project', id, 'resource_policy', resource_policy_id FROM public.projects
    UNION ALL SELECT 'project', id, 'storage_policy', storage_policy_id FROM public.projects
    UNION ALL SELECT 'project', id, 'storage_profile', storage_profile_id FROM public.projects
    UNION ALL SELECT 'project', id, 'session_profile', session_profile_id FROM public.projects
    UNION ALL SELECT 'domain', id, 'resource_policy', resource_policy_id FROM public.domains
    UNION ALL SELECT 'domain', id, 'storage_policy', storage_policy_id FROM public.domains
    UNION ALL SELECT 'domain', id, 'storage_profile', storage_profile_id FROM public.domains
    UNION ALL SELECT 'domain', id, 'session_profile', session_profile_id FROM public.domains
    UNION ALL SELECT 'user', user_id, 'resource_policy', resource_policy_id FROM public.user_resource_group_assignments
    UNION ALL SELECT 'user', user_id, 'session_profile', session_profile_id FROM public.user_resource_group_assignments
    UNION ALL SELECT 'project', project_id, 'resource_policy', resource_policy_id FROM public.project_resource_group_assignments
    UNION ALL SELECT 'project', project_id, 'session_profile', session_profile_id FROM public.project_resource_group_assignments
    UNION ALL SELECT 'domain', domain_id, 'resource_policy', resource_policy_id FROM public.domain_resource_group_assignments
    UNION ALL SELECT 'domain', domain_id, 'session_profile', session_profile_id FROM public.domain_resource_group_assignments
    UNION ALL SELECT 'user', user_id, 'storage_policy', storage_policy_id FROM public.user_storage_group_assignments
    UNION ALL SELECT 'user', user_id, 'storage_profile', storage_profile_id FROM public.user_storage_group_assignments
    UNION ALL SELECT 'project', project_id, 'storage_policy', storage_policy_id FROM public.project_storage_group_assignments
    UNION ALL SELECT 'project', project_id, 'storage_profile', storage_profile_id FROM public.project_storage_group_assignments
    UNION ALL SELECT 'domain', domain_id, 'storage_policy', storage_policy_id FROM public.domain_storage_group_assignments
    UNION ALL SELECT 'domain', domain_id, 'storage_profile', storage_profile_id FROM public.domain_storage_group_assignments
) s
WHERE s.entity_id IS NOT NULL;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT scope_node.id, entity_node.id, true
FROM pg_temp.policy_read r
JOIN public.virtual_entities scope_node ON scope_node.entity_type = r.scope_type AND scope_node.entity_id = r.scope_id
JOIN public.virtual_entities entity_node ON entity_node.entity_type = r.entity_type AND entity_node.entity_id = r.entity_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT m.id, 1, true
FROM pg_temp.policy_read r
JOIN public.virtual_entities scope_node ON scope_node.entity_type = r.scope_type AND scope_node.entity_id = r.scope_id
JOIN public.virtual_entities entity_node ON entity_node.entity_type = r.entity_type AND entity_node.entity_id = r.entity_id
JOIN public.entity_memberships m ON m.virtual_entity_id = scope_node.id AND m.member_entity_id = entity_node.id AND m.capped
ON CONFLICT (membership_id, permission) DO NOTHING;
