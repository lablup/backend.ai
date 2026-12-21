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

-- A ready admin user whose domain has no ready role made from the preset `domain_admin` would
-- lose its rights, so the file stops and names it.
SELECT pg_temp.fail_on_rows('ready admin users whose domain has no ready role of the preset domain_admin (run `manager seed apply` or create the role, then run the migration again)', $q$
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
