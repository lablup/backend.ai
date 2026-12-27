-- The device information of BEP-1105: the device models and the names drivers report for them, the
-- devices of a node, the devices a kernel got, the device model and the memory of one device of a
-- kernel, and the three GPU attribute names of an execution environment. It adds tables and
-- nullable columns only and changes no row.
--
-- Apply it with the manager and the worker stopped: it holds an ACCESS EXCLUSIVE lock on kernels,
-- a large table, until the commit, the build of its index included.

-- +goose Up

CREATE TABLE public.device_models (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    -- NULL is unknown: a driver does not report it.
    vendor text,
    -- Not unique: a MIG device has the name of its GPU and another memory.
    display_name text NOT NULL,
    generation text,
    memory numeric(24,6) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_device_models PRIMARY KEY (id),
    -- The target of the foreign keys that hold the memory too.
    CONSTRAINT uq_device_models_id_memory UNIQUE (id, memory),
    CONSTRAINT ck_device_models_vendor CHECK (vendor IS NULL OR vendor <> ''),
    CONSTRAINT ck_device_models_display_name CHECK (display_name <> ''),
    CONSTRAINT ck_device_models_generation CHECK (generation IS NULL OR generation <> ''),
    CONSTRAINT ck_device_models_memory CHECK (memory > 0)
);

CREATE INDEX ix_device_models_display_name ON public.device_models USING btree (display_name, id);
CREATE INDEX ix_device_models_created_at ON public.device_models USING btree (created_at, id);
CREATE INDEX ix_device_models_updated_at ON public.device_models USING btree (updated_at, id);

CREATE TABLE public.device_model_names (
    driver text NOT NULL,
    model_name text NOT NULL,
    memory numeric(24,6) NOT NULL,
    device_model_id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_device_model_names PRIMARY KEY (driver, model_name, memory),
    CONSTRAINT fk_device_model_names_device_model_id_device_models FOREIGN KEY (device_model_id, memory)
        REFERENCES public.device_models(id, memory) ON DELETE CASCADE,
    CONSTRAINT ck_device_model_names_driver CHECK (driver <> ''),
    CONSTRAINT ck_device_model_names_model_name CHECK (model_name <> ''),
    CONSTRAINT ck_device_model_names_memory CHECK (memory > 0)
);

CREATE INDEX ix_device_model_names_device_model_id ON public.device_model_names USING btree (device_model_id);

CREATE TABLE public.agent_devices (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    agent_id uuid NOT NULL,
    -- NULL is a device whose driver reports no model name.
    device_model_id uuid,
    -- The string the driver reports (`GPU-...` for NVIDIA). A device without one is identified by
    -- its location: driver, pool and device name.
    device_uuid text,
    driver text NOT NULL,
    pool text NOT NULL,
    device_name text NOT NULL,
    memory numeric(24,6) NOT NULL,
    shareable boolean DEFAULT false NOT NULL,
    attributes jsonb DEFAULT '{}' NOT NULL,
    gone_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_agent_devices PRIMARY KEY (id),
    -- A device that comes back uses the row it left, so a gone row counts too.
    CONSTRAINT uq_agent_devices_agent_id_device_uuid UNIQUE (agent_id, device_uuid),
    CONSTRAINT fk_agent_devices_agent_id_agents FOREIGN KEY (agent_id)
        REFERENCES public.agents(id) ON DELETE CASCADE,
    CONSTRAINT fk_agent_devices_device_model_id_device_models FOREIGN KEY (device_model_id, memory)
        REFERENCES public.device_models(id, memory) ON DELETE RESTRICT,
    CONSTRAINT ck_agent_devices_device_uuid CHECK (device_uuid IS NULL OR device_uuid <> ''),
    CONSTRAINT ck_agent_devices_driver CHECK (driver <> ''),
    CONSTRAINT ck_agent_devices_pool CHECK (pool <> ''),
    CONSTRAINT ck_agent_devices_device_name CHECK (device_name <> ''),
    CONSTRAINT ck_agent_devices_memory CHECK (memory > 0),
    CONSTRAINT ck_agent_devices_attributes_object CHECK (jsonb_typeof(attributes) = 'object')
);

-- Only for a device without a UUID: a replaced device stays as a gone row at the same location.
CREATE UNIQUE INDEX uq_agent_devices_location_without_uuid ON public.agent_devices USING btree (agent_id, driver, pool, device_name)
    WHERE device_uuid IS NULL;
CREATE INDEX ix_agent_devices_device_model_id ON public.agent_devices USING btree (device_model_id);
CREATE INDEX ix_agent_devices_gone_at ON public.agent_devices USING btree (gone_at, id) WHERE gone_at IS NOT NULL;

CREATE TABLE public.kernel_devices (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    kernel_id uuid NOT NULL,
    agent_device_id uuid NOT NULL,
    -- The memory of the device the kernel got.
    memory numeric(24,6) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_kernel_devices PRIMARY KEY (id),
    CONSTRAINT uq_kernel_devices_kernel_id_agent_device_id UNIQUE (kernel_id, agent_device_id),
    CONSTRAINT fk_kernel_devices_kernel_id_kernels FOREIGN KEY (kernel_id)
        REFERENCES public.kernels(id) ON DELETE CASCADE,
    CONSTRAINT fk_kernel_devices_agent_device_id_agent_devices FOREIGN KEY (agent_device_id)
        REFERENCES public.agent_devices(id) ON DELETE RESTRICT,
    CONSTRAINT ck_kernel_devices_memory CHECK (memory > 0)
);

CREATE INDEX ix_kernel_devices_agent_device_id ON public.kernel_devices USING btree (agent_device_id);

ALTER TABLE public.kernels
    ADD COLUMN device_model_id uuid,
    -- The memory of one device.
    ADD COLUMN device_memory numeric(24,6),
    ADD CONSTRAINT fk_kernels_device_model_id_device_models FOREIGN KEY (device_model_id, device_memory)
        REFERENCES public.device_models(id, memory) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_kernels_device_memory CHECK (device_memory IS NULL OR device_memory > 0),
    -- A kernel with a memory and no device model got a device with no model name.
    ADD CONSTRAINT ck_kernels_device_model_memory CHECK (device_model_id IS NULL OR device_memory IS NOT NULL);

CREATE INDEX ix_kernels_device_model_id ON public.kernels USING btree (device_model_id) WHERE device_model_id IS NOT NULL;

-- A NULL column is the default of the runtime.
ALTER TABLE public.execution_environments
    ADD COLUMN gpu_model_attribute text,
    ADD COLUMN gpu_generation_attribute text,
    ADD COLUMN gpu_uuid_attribute text,
    ADD CONSTRAINT ck_execution_environments_gpu_model_attribute CHECK (gpu_model_attribute IS NULL OR gpu_model_attribute <> ''),
    ADD CONSTRAINT ck_execution_environments_gpu_generation_attribute CHECK (gpu_generation_attribute IS NULL OR gpu_generation_attribute <> ''),
    ADD CONSTRAINT ck_execution_environments_gpu_uuid_attribute CHECK (gpu_uuid_attribute IS NULL OR gpu_uuid_attribute <> '');
