-- BEP-1102: `scope_admin` marks a role as the administrator of its scope. It carries the bit
-- UPDATE only and a role of a domain or a project holds it. This file deletes the rows of main
-- that do not fit (every other bit, and a role or preset of another scope type), then adds the
-- type to the presets `domain_admin` and `project_admin` and to the roles made from them.

-- +goose Up

-- A role and a preset that lose a row get a new `updated_at`, as every change of the permission
-- list does.
WITH removed AS (
    DELETE FROM public.permissions AS p
    USING public.roles AS r
    WHERE r.id = p.role_id AND p.entity_type = 'scope_admin'
      AND (p.permission <> 2 OR r.scope_type NOT IN ('domain', 'project'))
    RETURNING p.role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM removed);

WITH removed AS (
    DELETE FROM public.role_permission_presets AS x
    USING public.role_presets AS rp
    WHERE rp.id = x.role_preset_id AND x.entity_type = 'scope_admin'
      AND (x.permission <> 2 OR rp.scope_type NOT IN ('domain', 'project'))
    RETURNING x.role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM removed);

WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT id, 'scope_admin', 2
    FROM public.role_presets
    WHERE (name, scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project')) AND scope_id IS NULL
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'scope_admin', 2, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    WHERE (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project')) AND rp.scope_id IS NULL
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
