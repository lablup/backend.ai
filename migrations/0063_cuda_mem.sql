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
-- allocations takes at most. Zero for an agent that reports no devices.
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
