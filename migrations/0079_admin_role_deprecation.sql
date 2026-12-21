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
-- gets one, made as the creation of a domain makes it: the name from the preset template, the
-- role in the permission graph under the domain, and the permissions of the preset (the file
-- that adds `scope_admin` applies before this one). A preset of the domain wins over a preset
-- of every domain. A domain without a graph node is left to the check below.
CREATE TEMP TABLE admin_role_plan ON COMMIT DROP AS
SELECT x.domain_id, x.preset_id, x.auto_assign, public.uuid_generate_v7() AS role_id,
       left(CASE
                WHEN x.template IS NULL THEN left(x.preset_name, 55) || '-' || left(x.domain_id::text, 8)
                WHEN x.rendered = '' OR x.rendered ~ '\{\{|\{%|\{#' THEN 'domain-' || left(x.domain_id::text, 8) || '-role'
                ELSE x.rendered
            END, 64) AS name
FROM (
    SELECT DISTINCT ON (n.domain_id) n.domain_id, p.id AS preset_id, p.name AS preset_name, p.auto_assign,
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
    CROSS JOIN LATERAL (
        SELECT btrim(
            regexp_replace(regexp_replace(regexp_replace(coalesce(p.role_name_template, ''),
                '\{\{\s*scope\.id\s*\}\}', n.domain_id::text, 'g'),
                '\{\{\s*scope\.name\s*\}\}', replace(d.name, '\', '\\'), 'g'),
                '\{\{\s*scope\.type\s*\}\}', 'domain', 'g')) AS rendered
    ) AS r
    ORDER BY n.domain_id, (p.scope_id IS NULL), p.created_at, p.id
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

-- A ready admin user whose domain still has no such role (no preset `domain_admin`, or no graph
-- node of the domain) would lose its rights, so the file stops and names it.
SELECT pg_temp.fail_on_rows('ready admin users whose domain has no ready role of the preset domain_admin and the preset or the graph node of the domain is missing (run `manager seed apply` to create the preset, then run the migration again)', $q$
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
