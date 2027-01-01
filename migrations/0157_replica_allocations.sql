-- The schema for a replica that runs without a session. A resource allocation and a kernel device
-- record belong to a kernel or to a replica, a replica gets the columns of what the worker observes of it,
-- and a replica group the replica count the usage limits approved. It changes no row: the
-- allocations and device records that exist stay those of their kernels.
--
-- Apply it with the manager and the worker stopped: it holds an ACCESS EXCLUSIVE lock on
-- resource_allocations, a large table, until the commit, the validation of its constraints and the
-- build of its indexes included.

-- +goose Up

ALTER TABLE public.replicas
    -- The id the execution environment has for the replica, such as the UID of a Pod.
    ADD COLUMN runtime_id text,
    ADD COLUMN agent_id uuid,
    ADD COLUMN reason text,
    ADD COLUMN started_at timestamp with time zone,
    ADD COLUMN terminated_at timestamp with time zone,
    ADD CONSTRAINT ck_replicas_runtime_id CHECK (runtime_id IS NULL OR runtime_id <> ''),
    ADD CONSTRAINT uq_replicas_replica_group_id_runtime_id UNIQUE (replica_group_id, runtime_id),
    ADD CONSTRAINT fk_replicas_agent_id_agents FOREIGN KEY (agent_id)
        REFERENCES public.agents(id) ON DELETE RESTRICT;

CREATE INDEX ix_replicas_agent_id ON public.replicas USING btree (agent_id);

ALTER TABLE public.replica_groups
    -- 0 for a group that runs its replicas as sessions.
    ADD COLUMN approved_replica_count integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT ck_replica_groups_approved_replica_count CHECK (approved_replica_count >= 0);

ALTER TABLE public.resource_allocations
    ALTER COLUMN kernel_id DROP NOT NULL,
    ADD COLUMN replica_id uuid,
    ADD CONSTRAINT ck_resource_allocations_subject CHECK (num_nonnulls(kernel_id, replica_id) = 1),
    ADD CONSTRAINT uq_resource_allocations_replica_id UNIQUE (replica_id, resource_slot_type_id),
    ADD CONSTRAINT fk_resource_allocations_replica_id_replicas FOREIGN KEY (replica_id)
        REFERENCES public.replicas(id) ON DELETE CASCADE;

CREATE INDEX ix_resource_allocations_replica_id_occupied ON public.resource_allocations USING btree (replica_id) WHERE freed_at IS NULL;

ALTER TABLE public.kernel_devices
    ALTER COLUMN kernel_id DROP NOT NULL,
    ADD COLUMN replica_id uuid,
    ADD CONSTRAINT ck_kernel_devices_subject CHECK (num_nonnulls(kernel_id, replica_id) = 1),
    ADD CONSTRAINT uq_kernel_devices_replica_id_agent_device_id UNIQUE (replica_id, agent_device_id),
    ADD CONSTRAINT fk_kernel_devices_replica_id_replicas FOREIGN KEY (replica_id)
        REFERENCES public.replicas(id) ON DELETE CASCADE;
