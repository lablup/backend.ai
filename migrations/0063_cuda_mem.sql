-- The GPU of v2 is one resource slot, cuda.mem (bytes), and the device information (BEP-1091).
-- A kernel group asks for whole devices in cuda_devices; its cuda.mem allocation is then settled
-- on the agent as the device memory times the number of devices. An agent reports the number of
-- its devices and the memory of one device with the capacity of cuda.mem. A scheduling profile
-- sets the memory that one cuda.shares of a request stands for.

-- +goose Up

ALTER TABLE public.kernel_groups
    ADD COLUMN cuda_devices integer DEFAULT 0 NOT NULL,
    ADD CONSTRAINT ck_kernel_groups_cuda_devices_non_negative CHECK (cuda_devices >= 0);

ALTER TABLE public.agent_resources
    ADD COLUMN device_count integer,
    ADD COLUMN device_memory numeric(24,6),
    ADD CONSTRAINT ck_agent_resources_devices CHECK (
        (device_count IS NULL AND device_memory IS NULL) OR (device_count > 0 AND device_memory > 0)
    );

ALTER TABLE public.scheduling_profiles
    ADD COLUMN cuda_share_unit_memory bigint DEFAULT 2147483648 NOT NULL,
    ADD CONSTRAINT ck_scheduling_profiles_cuda_share_unit_memory CHECK (cuda_share_unit_memory > 0);

-- The number of devices of the agent that no kernel holds: the devices of the whole-device
-- allocations that are reserved or used, and the devices the memory held by the other
-- allocations takes at least. It does not look at the devices one by one, so a request of memory
-- that no single device has room for can still find the agent free. Zero for an agent that
-- reports no devices.
-- +goose StatementBegin
CREATE FUNCTION public.agent_free_cuda_devices(p_agent_id uuid) RETURNS integer
LANGUAGE sql STABLE AS $$
    SELECT GREATEST(0, r.device_count - held.devices
        - ceil(GREATEST(0, r.prereserved + r.reserved + r.used - held.devices * r.device_memory) / r.device_memory))::integer
    FROM public.agent_resources r
    JOIN public.resource_slot_types t ON t.id = r.resource_slot_type_id AND t.slot_name = 'cuda.mem'
    CROSS JOIN LATERAL (
        SELECT COALESCE(sum(g.cuda_devices), 0)::integer AS devices
        FROM public.resource_allocations al
        JOIN public.kernels k ON k.id = al.kernel_id
        JOIN public.kernel_groups g ON g.id = k.kernel_group_id
        WHERE al.resource_slot_type_id = r.resource_slot_type_id AND al.freed_at IS NULL
            AND k.agent_id = r.agent_id AND (al.reserved > 0 OR COALESCE(al.used, 0) > 0)
    ) held
    WHERE r.agent_id = p_agent_id AND r.device_count IS NOT NULL
$$;
-- +goose StatementEnd

-- The slot type cuda.mem, with the node and the edges a slot type created in the public scope
-- has (as 0030 makes them): the node, the self own and govern rows, and the global and public
-- scopes owning and governing it. A slot type that 0030 or 0040 added from a name (disabled)
-- becomes the enabled bytes type; any other row of the name stays as it is.
CREATE TEMPORARY TABLE pg_temp.new_cuda_mem_type ON COMMIT DROP AS
WITH ins AS (
    INSERT INTO public.resource_slot_types (slot_name, slot_type, required, enabled, display_name, description, display_unit, display_icon, number_format_binary, number_format_round_length, rank)
    VALUES ('cuda.mem', 'bytes', false, true, 'GPU', 'CUDA-capable GPU memory', 'GiB', 'nvidia', true, 0, 300)
    ON CONFLICT (slot_name) DO UPDATE SET slot_type = 'bytes', enabled = true, display_name = 'GPU',
        description = 'CUDA-capable GPU memory', display_unit = 'GiB', display_icon = 'nvidia',
        number_format_binary = true, number_format_round_length = 0, rank = 300, updated_at = now()
    WHERE NOT public.resource_slot_types.enabled
    RETURNING id
)
SELECT id FROM ins;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'resource_slot_type', id FROM pg_temp.new_cuda_mem_type
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.new_cuda_mem_type n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.new_cuda_mem_type n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.new_cuda_mem_type n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name IN ('global', 'public')
) g
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.new_cuda_mem_type n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name IN ('global', 'public')
) g
ON CONFLICT DO NOTHING;

-- cuda.device and cuda.shares are no slots of a session any more: a request names them as
-- inputs only. The rows of every table that refers to them are kept and counted here.
-- +goose StatementBegin
DO $$
DECLARE
    ref record;
    n bigint;
BEGIN
    FOR ref IN
        SELECT c.conrelid::regclass AS tbl, a.attname AS col, ra.attname AS target
        FROM pg_constraint c
        JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
        JOIN pg_attribute ra ON ra.attrelid = c.confrelid AND ra.attnum = c.confkey[1]
        WHERE c.contype = 'f' AND c.confrelid = 'public.resource_slot_types'::regclass AND array_length(c.conkey, 1) = 1
    LOOP
        EXECUTE format('SELECT count(*) FROM %s t JOIN public.resource_slot_types s ON s.%I = t.%I WHERE s.slot_name IN (''cuda.device'', ''cuda.shares'')', ref.tbl, ref.target, ref.col) INTO n;
        IF n > 0 THEN
            RAISE NOTICE '% rows of % name cuda.device or cuda.shares and stay as they are', n, ref.tbl;
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd
