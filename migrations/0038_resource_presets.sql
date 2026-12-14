-- A resource preset refers to its resource group by id, and its slots are rows of a table. A preset
-- whose group name matches no resource group belongs to a group that was deleted, so it is
-- deleted too: a NULL group would show it to every user.

-- +goose Up

ALTER TABLE public.resource_presets
    ADD COLUMN resource_group_id uuid,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

UPDATE public.resource_presets p
SET resource_group_id = g.id
FROM public.resource_groups g
WHERE g.name = p.scaling_group_name;

-- +goose StatementBegin
DO $$
DECLARE
    gone record;
BEGIN
    FOR gone IN
        DELETE FROM public.resource_presets p
        WHERE p.scaling_group_name IS NOT NULL AND p.resource_group_id IS NULL
        RETURNING p.id, p.name, p.scaling_group_name
    LOOP
        RAISE NOTICE 'resource preset % is deleted: its resource group % does not exist', gone.name, gone.scaling_group_name;
        -- The node goes with its edges, the shares and the roles that it scopes; labels and
        -- fields have no foreign key to it.
        DELETE FROM public.entity_labels WHERE entity_type = 'resource_preset' AND entity_id = gone.id;
        DELETE FROM public.entity_fields WHERE entity_type = 'resource_preset' AND entity_id = gone.id::text;
        DELETE FROM public.entity_shares WHERE target_entity_type = 'resource_preset' AND target_entity_id = gone.id;
        DELETE FROM public.virtual_entities WHERE entity_type = 'resource_preset' AND entity_id = gone.id;
    END LOOP;
END
$$;
-- +goose StatementEnd

CREATE TABLE public.resource_preset_slots (
    resource_preset_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    quantity numeric(24,6) NOT NULL,
    CONSTRAINT pk_resource_preset_slots PRIMARY KEY (resource_preset_id, resource_slot_type_id),
    CONSTRAINT fk_resource_preset_slots_resource_preset_id_resource_presets FOREIGN KEY (resource_preset_id) REFERENCES public.resource_presets(id) ON DELETE CASCADE,
    CONSTRAINT fk_resource_preset_slots_slot_type FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_resource_preset_slots_resource_slot_type_id ON public.resource_preset_slots USING btree (resource_slot_type_id);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.preset_slot(preset text, slot text, v jsonb) RETURNS uuid
LANGUAGE plpgsql AS $$
DECLARE
    found_id uuid;
BEGIN
    SELECT id INTO found_id FROM public.resource_slot_types WHERE slot_name = slot;
    IF found_id IS NULL THEN
        RAISE EXCEPTION 'resource preset % has the slot %, which resource_slot_types does not have', preset, slot;
    END IF;
    RETURN found_id;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.preset_quantity(preset text, slot text, v jsonb) RETURNS numeric
LANGUAGE plpgsql AS $$
DECLARE
    t text := v #>> '{}';
BEGIN
    IF jsonb_typeof(v) = 'null' THEN
        RAISE EXCEPTION 'resource preset % has the slot % with the value null, want a number', preset, slot;
    END IF;
    IF t::numeric >= 1000000000000000000 THEN
        RAISE EXCEPTION 'resource preset % has the slot % with the value %, which is too large to store', preset, slot, t;
    END IF;
    RETURN t::numeric;
EXCEPTION WHEN invalid_text_representation OR null_value_not_allowed THEN
    RAISE EXCEPTION 'resource preset % has the slot % with the value %, want a number', preset, slot, t;
END
$$;
-- +goose StatementEnd

INSERT INTO public.resource_preset_slots (resource_preset_id, resource_slot_type_id, quantity)
SELECT p.id, pg_temp.preset_slot(p.name, s.key, s.value), pg_temp.preset_quantity(p.name, s.key, s.value)
FROM public.resource_presets p
CROSS JOIN LATERAL jsonb_each(CASE WHEN jsonb_typeof(p.resource_slots) = 'object' THEN p.resource_slots ELSE '{}'::jsonb END) s;

ALTER TABLE public.resource_presets
    DROP COLUMN scaling_group_name,
    DROP COLUMN resource_slots,
    ADD CONSTRAINT fk_resource_presets_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE;

CREATE UNIQUE INDEX uq_resource_presets_name_without_group ON public.resource_presets USING btree (name) WHERE resource_group_id IS NULL;
CREATE UNIQUE INDEX uq_resource_presets_group_name ON public.resource_presets USING btree (resource_group_id, name) WHERE resource_group_id IS NOT NULL;
CREATE INDEX ix_resource_presets_created_at ON public.resource_presets USING btree (created_at);

DROP FUNCTION pg_temp.preset_quantity(text, text, jsonb);
DROP FUNCTION pg_temp.preset_slot(text, text, jsonb);
