-- BEP-1105: every signed-in user reads the device models. This gives READ of the type
-- `device_model` to the preset public_member of an existing installation and to its role, as the
-- seed file has it. A preset and a role that gain the row get a new `updated_at`.

-- +goose Up

WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT rp.id, 'device_model', 1
    FROM public.role_presets AS rp
    JOIN public.global_entities AS ge ON ge.id = rp.scope_id AND ge.name = 'public'
    WHERE rp.name = 'public_member' AND rp.scope_type = 'global'
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'device_model', 1, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    JOIN public.global_entities AS ge ON ge.id = rp.scope_id AND ge.name = 'public'
    WHERE rp.name = 'public_member' AND rp.scope_type = 'global'
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
