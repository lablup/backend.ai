-- BEP-1102: the system role `admin` goes. An admin user becomes a user and gets the role
-- `domain_admin` of its own domain; `users.role` no longer allows `admin`. The login method
-- instances lose `role_cap` and `create_role`: a user a login creates is a `user`. The
-- `scope_admin` of the roles made from the preset `domain_admin` is added by an earlier file.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION pg_temp.fail_on_rows(reason text, id_query text) RETURNS void
    LANGUAGE plpgsql
    AS $$
DECLARE
    total bigint;
    listed text;
BEGIN
    EXECUTE pg_catalog.format($f$
        SELECT pg_catalog.count(*),
               pg_catalog.string_agg(x.i::text || COALESCE(' (' || x.n || ')', ''), ', ' ORDER BY x.rn) FILTER (WHERE x.rn <= 20)
        FROM (SELECT t.i, t.n, pg_catalog.row_number() OVER (ORDER BY t.i::text) AS rn FROM (%s) AS t(i, n)) AS x
    $f$, id_query) INTO total, listed;
    IF total > 0 THEN
        RAISE EXCEPTION '%: % rows (at most 20 listed): %', reason, total, listed;
    END IF;
END
$$;
-- +goose StatementEnd

-- The domain of a ready admin user that has no ready role made from the preset `domain_admin`
-- gets a role from each ready preset of that name that has a role in no state in the domain, as
-- the creation of a domain makes them: the name from the preset template, the role in the
-- permission graph under the domain, and the permissions of the preset (the file that adds
-- `scope_admin` applies before this one). A deleted role of the preset is not made again: the
-- unique index of (preset, scope) counts it, and the user deleted it, so the check below names
-- the admin users of that domain. A domain without a graph node is left to the check as well.
CREATE TEMP TABLE admin_role_plan ON COMMIT DROP AS
SELECT x.domain_id, x.preset_id, x.auto_assign, public.uuid_generate_v7() AS role_id,
       left(CASE
                WHEN x.template IS NULL THEN left(x.preset_name, 55) || '-' || left(x.domain_id::text, 8)
                WHEN x.rendered = '' OR x.rendered ~ '\{\{|\{%|\{#' THEN 'domain-' || left(x.domain_id::text, 8) || '-role'
                ELSE x.rendered
            END, 64) AS name
FROM (
    SELECT n.domain_id, p.id AS preset_id, p.name AS preset_name, p.auto_assign,
           p.role_name_template AS template, r.rendered
    FROM (
        SELECT DISTINCT u.domain_id
        FROM public.users u
        WHERE u.role = 'admin' AND u.state = 'ready'
          AND NOT EXISTS (
              SELECT 1
              FROM public.roles r
              JOIN public.role_presets p ON p.id = r.role_preset_id
              WHERE p.name = 'domain_admin' AND p.state = 'ready' AND p.scope_type = 'domain'
                AND r.state = 'ready' AND r.scope_type = 'domain' AND r.scope_id = u.domain_id)
    ) AS n
    JOIN public.domains d ON d.id = n.domain_id
    JOIN public.virtual_entities dn ON dn.entity_type = 'domain' AND dn.entity_id = n.domain_id
    JOIN public.role_presets p ON p.name = 'domain_admin' AND p.state = 'ready' AND p.scope_type = 'domain'
        AND (p.scope_id IS NULL OR p.scope_id = n.domain_id)
    -- The placeholders `{{ scope.id }}`, `{{ scope.name }}` and `{{ scope.type }}` are replaced in
    -- one pass over the template, and the result is trimmed of the white space Go trims.
    CROSS JOIN LATERAL (
        SELECT btrim(coalesce(string_agg(s.part || coalesce(CASE m.kind
                       WHEN 'id' THEN n.domain_id::text WHEN 'name' THEN d.name WHEN 'type' THEN 'domain' END, ''), '' ORDER BY s.i), ''),
                     E' \t\n\r\f' || chr(11)) AS rendered
        FROM (
            SELECT i, (regexp_split_to_array(coalesce(p.role_name_template, ''), '\{\{\s*scope\.(?:id|name|type)\s*\}\}'))[i] AS part
            FROM generate_series(1, array_length(regexp_split_to_array(coalesce(p.role_name_template, ''), '\{\{\s*scope\.(?:id|name|type)\s*\}\}'), 1)) AS i
        ) AS s
        LEFT JOIN (
            SELECT mm.i, mm.m[1] AS kind
            FROM regexp_matches(coalesce(p.role_name_template, ''), '\{\{\s*scope\.(id|name|type)\s*\}\}', 'g') WITH ORDINALITY AS mm(m, i)
        ) AS m ON m.i = s.i
    ) AS r
    WHERE NOT EXISTS (
        SELECT 1 FROM public.roles e
        WHERE e.role_preset_id = p.id AND e.scope_type = 'domain' AND e.scope_id = n.domain_id)
) AS x;

INSERT INTO public.roles (id, name, source, state, auto_assign, role_preset_id, scope_type, scope_id)
SELECT role_id, name, 'system', 'ready', auto_assign, preset_id, 'domain', domain_id
FROM admin_role_plan;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'role', role_id FROM admin_role_plan
ON CONFLICT (entity_type, entity_id) DO NOTHING;

-- The role owns and governs itself, and the domain owns and governs the role.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT rn.id, rn.id, false
FROM admin_role_plan pl
JOIN public.virtual_entities rn ON rn.entity_type = 'role' AND rn.entity_id = pl.role_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT rn.id, rn.id, NULL
FROM admin_role_plan pl
JOIN public.virtual_entities rn ON rn.entity_type = 'role' AND rn.entity_id = pl.role_id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT dn.id, rn.id, false
FROM admin_role_plan pl
JOIN public.virtual_entities rn ON rn.entity_type = 'role' AND rn.entity_id = pl.role_id
JOIN public.virtual_entities dn ON dn.entity_type = 'domain' AND dn.entity_id = pl.domain_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT rn.id, dn.id, NULL
FROM admin_role_plan pl
JOIN public.virtual_entities rn ON rn.entity_type = 'role' AND rn.entity_id = pl.role_id
JOIN public.virtual_entities dn ON dn.entity_type = 'domain' AND dn.entity_id = pl.domain_id
ON CONFLICT DO NOTHING;

INSERT INTO public.permissions (role_id, entity_type, permission)
SELECT pl.role_id, x.entity_type, x.permission
FROM admin_role_plan pl
JOIN public.role_permission_presets x ON x.role_preset_id = pl.preset_id;

-- A ready admin user whose domain still has no such role (no preset `domain_admin`, no graph node
-- of the domain, or a deleted role of the preset) would lose its rights, so the file stops and names it.
SELECT pg_temp.fail_on_rows('ready admin users whose domain has no ready role of the preset domain_admin and cannot get one. Fix the cause, then run the migration again: run `manager seed apply` if the preset domain_admin is missing; restore the deleted domain_admin role of the domain (state ready, deleted_at NULL); add the missing graph node of the domain (a virtual_entities row of type domain); or set users.role to user for the listed users, who then lose the rights of the domain admin', $q$
    SELECT u.id, u.username
    FROM public.users u
    WHERE u.role = 'admin' AND u.state = 'ready'
      AND NOT EXISTS (
          SELECT 1
          FROM public.roles r
          JOIN public.role_presets p ON p.id = r.role_preset_id
          WHERE p.name = 'domain_admin' AND p.state = 'ready' AND p.scope_type = 'domain'
            AND r.state = 'ready' AND r.scope_type = 'domain' AND r.scope_id = u.domain_id)
$q$);

DROP FUNCTION pg_temp.fail_on_rows(text, text);

INSERT INTO public.role_user_relations (user_id, role_id)
SELECT u.id, r.id
FROM public.users u
JOIN public.roles r ON r.scope_type = 'domain' AND r.scope_id = u.domain_id AND r.state = 'ready'
JOIN public.role_presets p ON p.id = r.role_preset_id AND p.name = 'domain_admin' AND p.state = 'ready' AND p.scope_type = 'domain'
WHERE u.role = 'admin' AND u.state = 'ready'
ON CONFLICT (user_id, role_id) DO NOTHING;

UPDATE public.users SET role = 'user', updated_at = now() WHERE role = 'admin';

ALTER TABLE public.users DROP CONSTRAINT IF EXISTS ck_users_role;
ALTER TABLE public.users
    ADD CONSTRAINT ck_users_role CHECK (role IN ('superadmin', 'user', 'monitor'));

ALTER TABLE public.auth_providers
    DROP CONSTRAINT IF EXISTS ck_auth_providers_create_template,
    DROP CONSTRAINT IF EXISTS ck_auth_providers_create_role_cap,
    DROP CONSTRAINT IF EXISTS ck_auth_providers_create_role,
    DROP CONSTRAINT IF EXISTS ck_auth_providers_role_cap,
    DROP COLUMN IF EXISTS role_cap,
    DROP COLUMN IF EXISTS create_role;
ALTER TABLE public.auth_providers
    ADD CONSTRAINT ck_auth_providers_create_template CHECK (provisioning <> 'create' OR (create_domain_id IS NOT NULL AND create_resource_policy_id IS NOT NULL));
