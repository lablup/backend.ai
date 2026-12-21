-- BEP-1102: `scope_admin` marks a role as the administrator of its scope. It carries the bit
-- UPDATE only and a role of a domain or a project holds it. This file adds it to the presets
-- `domain_admin` and `project_admin` and to the roles made from them.

-- +goose Up

INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
SELECT id, 'scope_admin', 2
FROM public.role_presets
WHERE (name, scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'))
ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING;

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'scope_admin', 2, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    WHERE (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'))
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);

UPDATE public.role_presets SET updated_at = now()
WHERE (name, scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'));
