-- The count, the memory and the shareable number of the GPUs of a node that agent_resources kept
-- beside the capacity of cuda.mem. agent_devices holds the devices one by one (BEP-1105). It drops
-- the three columns, their checks and agent_free_cuda_devices, which reads them.
--
-- Apply it with the manager and the worker stopped: an old worker writes the columns and reads
-- them when it makes a kernel. It holds an ACCESS EXCLUSIVE lock on agent_resources until the
-- commit. The values are not kept.

-- +goose Up

DROP FUNCTION public.agent_free_cuda_devices(uuid);

ALTER TABLE public.agent_resources
    DROP CONSTRAINT ck_agent_resources_device_shareable,
    DROP CONSTRAINT ck_agent_resources_devices,
    DROP COLUMN device_shareable,
    DROP COLUMN device_memory,
    DROP COLUMN device_count;
