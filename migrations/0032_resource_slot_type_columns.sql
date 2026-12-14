-- The columns of resource_slot_types: the number format becomes two columns and the slot type
-- is a checked value. The primary key is already the UUID id.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT slot_name, slot_type INTO bad FROM public.resource_slot_types
    WHERE slot_type NOT IN ('count', 'bytes', 'unique', 'unified')
    ORDER BY slot_name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'resource slot type % has the slot type %, want count, bytes, unique or unified',
            bad.slot_name, bad.slot_type;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.resource_slot_types
    ADD COLUMN number_format_binary boolean DEFAULT false NOT NULL,
    ADD COLUMN number_format_round_length integer DEFAULT 0 NOT NULL;

UPDATE public.resource_slot_types
SET number_format_binary = COALESCE((number_format ->> 'binary')::boolean, false),
    number_format_round_length = COALESCE((number_format ->> 'round_length')::integer, 0);

ALTER TABLE public.resource_slot_types
    DROP COLUMN number_format,
    ADD CONSTRAINT ck_resource_slot_types_slot_type CHECK (slot_type IN ('count', 'bytes', 'unique', 'unified'));

CREATE INDEX ix_resource_slot_types_rank ON public.resource_slot_types USING btree (rank);
CREATE INDEX ix_resource_slot_types_created_at ON public.resource_slot_types USING btree (created_at);
