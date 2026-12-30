-- BEP-1092: an ingress gateway is created in its ingress gateway group only, so a domain or a
-- project that may use the group reads it, and the default roles of project members, project
-- admins and domain admins read ingress gateways. The global scope leaves the graph of the
-- existing ones; a role of it reaches them through the group it governs.
--
-- Stop the manager: an old one creates an ingress gateway in the global scope.

-- +goose Up

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'ingress_gateway_group', id FROM public.ingress_gateway_groups
UNION ALL SELECT 'ingress_gateway', id FROM public.ingress_gateways
ON CONFLICT (entity_type, entity_id) DO NOTHING;

-- The group owns and governs the ingress gateway, as a create makes it.
INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT gn.id, n.id, false
FROM public.ingress_gateways g
JOIN public.virtual_entities n ON n.entity_type = 'ingress_gateway' AND n.entity_id = g.id
JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_gateway_group' AND gn.entity_id = g.ingress_gateway_group_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT n.id, gn.id, NULL
FROM public.ingress_gateways g
JOIN public.virtual_entities n ON n.entity_type = 'ingress_gateway' AND n.entity_id = g.id
JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_gateway_group' AND gn.entity_id = g.ingress_gateway_group_id
ON CONFLICT DO NOTHING;

DELETE FROM public.entity_memberships m
USING public.virtual_entities n, public.virtual_entities s, public.global_entities ge
WHERE m.member_entity_id = n.id AND n.entity_type = 'ingress_gateway'
  AND m.virtual_entity_id = s.id AND s.entity_type = 'global' AND s.entity_id = ge.id AND ge.name = 'global';

DELETE FROM public.scope_bindings b
USING public.virtual_entities n, public.virtual_entities s, public.global_entities ge
WHERE b.virtual_entity_id = n.id AND n.entity_type = 'ingress_gateway'
  AND b.scope_entity_id = s.id AND s.entity_type = 'global' AND s.entity_id = ge.id AND ge.name = 'global';

-- The READ of ingress gateways for the seed presets. A preset and a role that gain a row get a new
-- `updated_at`.
WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT rp.id, 'ingress_gateway', 1
    FROM public.role_presets AS rp
    WHERE rp.scope_id IS NULL
      AND (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('project_member', 'project'))
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'ingress_gateway', 1, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    WHERE rp.scope_id IS NULL
      AND (rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('project_member', 'project'))
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
