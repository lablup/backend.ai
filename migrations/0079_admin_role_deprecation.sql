-- BEP-1102: the system role `admin` goes. An admin user becomes a user and gets the role
-- `domain_admin` of its own domain; `users.role` no longer allows `admin`. The login method
-- instances lose `role_cap` and `create_role`: a user a login creates is a `user`. The
-- `scope_admin` of the roles made from the preset `domain_admin` is added by an earlier file.

-- +goose Up

-- An admin user whose domain has no ready role made from the preset `domain_admin` would lose its
-- rights, so the file stops and names it.
-- +goose StatementBegin
DO $$
DECLARE
    total bigint;
    listed text;
BEGIN
    SELECT count(*), string_agg(x.id::text || ' (' || x.username || ')', ', ' ORDER BY x.rn) FILTER (WHERE x.rn <= 20)
    INTO total, listed
    FROM (
        SELECT u.id, u.username, row_number() OVER (ORDER BY u.id) AS rn
        FROM public.users u
        WHERE u.role = 'admin'
          AND NOT EXISTS (
              SELECT 1
              FROM public.roles r
              JOIN public.role_presets p ON p.id = r.role_preset_id
              WHERE p.name = 'domain_admin' AND r.state = 'ready'
                AND r.scope_type = 'domain' AND r.scope_id = u.domain_id)
    ) AS x;
    IF total > 0 THEN
        RAISE EXCEPTION 'admin users whose domain has no ready role of the preset domain_admin: % users (at most 20 listed): %', total, listed;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.role_user_relations (user_id, role_id)
SELECT u.id, r.id
FROM public.users u
JOIN public.roles r ON r.scope_type = 'domain' AND r.scope_id = u.domain_id AND r.state = 'ready'
JOIN public.role_presets p ON p.id = r.role_preset_id AND p.name = 'domain_admin'
WHERE u.role = 'admin'
ON CONFLICT (user_id, role_id) DO NOTHING;

UPDATE public.users SET role = 'user' WHERE role = 'admin';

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
