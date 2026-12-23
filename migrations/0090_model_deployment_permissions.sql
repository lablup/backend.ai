-- BEP-1104: every deployment that names a model becomes a model deployment, so a role or a role
-- preset that has a bit of `deployment` gets the same bit of `model_deployment`, with its field
-- limit. 0084 gave the type to the seed presets and their roles only; this covers the roles and
-- presets people made. A row that exists stays. A `model_deployment` bit that an administrator
-- removed after 0084 cannot be told from one that was never there, so it is added again. A preset
-- and a role that gain a row get a new `updated_at`.

-- +goose Up

WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT p.role_preset_id, 'model_deployment', p.permission
    FROM public.role_permission_presets AS p
    WHERE p.entity_type = 'deployment'
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT p.role_id, 'model_deployment', p.permission, p.all_fields
    FROM public.permissions AS p
    WHERE p.entity_type = 'deployment'
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING id, role_id, permission
),
fields AS (
    INSERT INTO public.permission_fields (permission_id, path)
    SELECT a.id, f.path
    FROM added AS a
    JOIN public.permissions AS p ON p.role_id = a.role_id AND p.entity_type = 'deployment' AND p.permission = a.permission
    JOIN public.permission_fields AS f ON f.permission_id = p.id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
