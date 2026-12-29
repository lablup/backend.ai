-- BEP-1092: the permission USE (32), the use of the apps of a session or a deployment. A role, a
-- role preset, a live entity share and a permission stored on the permission graph that have
-- UPDATE (2) on one of the two types get USE too. The presets `domain_admin` and `project_admin`
-- and the roles made from them get no USE on `session`, and neither does a permission or a cap of
-- UPDATE limited to some fields. A role preset and a role that gain a row get a new `updated_at`.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    preset_rows bigint;
    role_rows bigint;
    cap_rows bigint;
    share_rows bigint;
    binding_rows bigint;
    limited_rows bigint;
BEGIN
    WITH added AS (
        INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
        SELECT x.role_preset_id, x.entity_type, 32
        FROM public.role_permission_presets AS x
        JOIN public.role_presets AS rp ON rp.id = x.role_preset_id
        WHERE x.permission = 2
          AND (x.entity_type = 'deployment' OR (x.entity_type = 'session'
              AND (rp.name, rp.scope_type) NOT IN (('domain_admin', 'domain'), ('project_admin', 'project'))))
        ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
        RETURNING role_preset_id
    ),
    touched AS (
        UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added)
    )
    SELECT pg_catalog.count(*) INTO preset_rows FROM added;

    WITH added AS (
        INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
        SELECT p.role_id, p.entity_type, 32, true
        FROM public.permissions AS p
        JOIN public.roles AS r ON r.id = p.role_id
        WHERE p.permission = 2 AND p.all_fields
          AND (p.entity_type = 'deployment' OR (p.entity_type = 'session' AND NOT EXISTS (
              SELECT 1 FROM public.role_presets AS rp
              WHERE rp.id = r.role_preset_id
                AND (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project')))))
        ON CONFLICT (role_id, entity_type, permission) DO NOTHING
        RETURNING role_id
    ),
    touched AS (
        UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added)
    )
    SELECT pg_catalog.count(*) INTO role_rows FROM added;

    -- The caps of the capped edges to a session or a deployment, as an accepted share makes them.
    INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
    SELECT c.membership_id, 32, true
    FROM public.entity_membership_caps AS c
    JOIN public.entity_memberships AS m ON m.id = c.membership_id
    JOIN public.virtual_entities AS n ON n.id = m.member_entity_id
    WHERE c.permission = 2 AND c.all_fields AND n.entity_type IN ('session', 'deployment')
    ON CONFLICT (membership_id, permission) DO NOTHING;
    GET DIAGNOSTICS cap_rows = ROW_COUNT;

    -- A share with no cap allows every operation already.
    UPDATE public.entity_shares SET permission_cap = permission_cap | 32, updated_at = now()
    WHERE target_entity_type IN ('session', 'deployment') AND status IN ('pending', 'accepted')
      AND permission_cap & 2 <> 0 AND permission_cap & 32 = 0;
    GET DIAGNOSTICS share_rows = ROW_COUNT;

    -- The caps of the governing edges. A NULL cap is every operation already, and USE on an edge
    -- gives nothing but what a role holds on a session or a deployment.
    UPDATE public.scope_bindings SET permission_cap = permission_cap | 32
    WHERE permission_cap & 2 <> 0 AND permission_cap & 32 = 0;
    GET DIAGNOSTICS binding_rows = ROW_COUNT;

    SELECT (SELECT pg_catalog.count(*) FROM public.permissions AS p
            WHERE p.permission = 2 AND NOT p.all_fields AND p.entity_type IN ('session', 'deployment'))
        + (SELECT pg_catalog.count(*) FROM public.entity_membership_caps AS c
            JOIN public.entity_memberships AS m ON m.id = c.membership_id
            JOIN public.virtual_entities AS n ON n.id = m.member_entity_id
            WHERE c.permission = 2 AND NOT c.all_fields AND n.entity_type IN ('session', 'deployment'))
    INTO limited_rows;

    RAISE NOTICE 'added USE: % role preset permissions, % role permissions, % membership caps, % entity shares, % scope bindings; % permissions and caps of UPDATE limited to some fields got none', preset_rows, role_rows, cap_rows, share_rows, binding_rows, limited_rows;
END
$$;
-- +goose StatementEnd
