-- The rows a new install needs before the WebUI can open: the three app config definitions the
-- WebUI reads, and the slot types cpu and mem with the display format the WebUI shows (mem in
-- binary units). Each row has the node and the edges a row created through the API has: the node,
-- the self own and govern rows, and the scopes it is created in (a definition in global, a slot
-- type in global and public, as 0063 makes them). A row that exists keeps its values.
-- The allow list of the definitions is an operator's value and comes with `manager seed apply`.
-- This file is the source of the three definitions; their seed file only repeats them.

-- +goose Up

INSERT INTO public.app_config_definitions (name)
VALUES ('userConfig'), ('domainConfig'), ('publicConfigByDomain')
ON CONFLICT DO NOTHING;

-- A cpu or mem row that exists is kept as it is, also when it is disabled or in decimal units: it
-- was made on purpose or by an earlier migration from a name, and this file does not change it.
INSERT INTO public.resource_slot_types (id, slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon, number_format_binary, number_format_round_length, rank)
VALUES
    ('eff6619c-a85c-40f4-ae59-608b0f683b4f', 'cpu', 'count', true, true, 'CPU', 'CPU', 'Core', 'cpu', false, 0, 100),
    ('9d1a589e-2a78-491e-97d0-32d2a0079564', 'mem', 'bytes', true, true, 'RAM', 'Memory', 'GiB', 'ram', true, 0, 200)
ON CONFLICT DO NOTHING;

CREATE TEMPORARY TABLE pg_temp.default_nodes ON COMMIT DROP AS
SELECT 'app_config_definition'::text AS entity_type, id AS entity_id, ARRAY['global']::text[] AS scopes
FROM public.app_config_definitions
WHERE name IN ('userConfig', 'domainConfig', 'publicConfigByDomain')
UNION ALL
SELECT 'resource_slot_type', id, ARRAY['global', 'public']
FROM public.resource_slot_types
WHERE slot_name IN ('cpu', 'mem');

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT entity_type, entity_id FROM pg_temp.default_nodes
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.default_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.default_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.default_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
JOIN public.global_entities ge ON ge.name = ANY (n.scopes)
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.default_nodes n ON n.entity_type = ve.entity_type AND n.entity_id = ve.entity_id
JOIN public.global_entities ge ON ge.name = ANY (n.scopes)
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
ON CONFLICT DO NOTHING;
