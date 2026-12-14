-- The agent: the status moves to the observation tables (BEP-1087), the capacity rows and the
-- installed images refer to the agent by its id, and the columns the API does not read are dropped.
-- The kernels and the sessions that name an agent change in the migration of the sessions.

-- +goose Up

-- The status of an agent is an observed value: one runtime object per agent and one observation row
-- that keeps the time of the last change. A LOST agent keeps lost_at, the others status_changed;
-- the time of the migration stands in for a missing one.
INSERT INTO public.runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
SELECT 'node', a.name, 'agent', a.id, lower(a.status::text), NULL, '{}'
FROM public.agents a;

INSERT INTO public.runtime_observations (created_at, runtime_object_id, target_type, target_id, observed_state, observed_at, observed)
SELECT t.changed_at, ro.id, 'agent', a.id, ro.observed_state, t.changed_at, '{}'
FROM public.agents a
JOIN public.runtime_objects ro ON ro.target_type = 'agent' AND ro.target_id = a.id
CROSS JOIN LATERAL (
    SELECT CASE WHEN a.status::text = 'LOST' THEN COALESCE(a.lost_at, now()) ELSE COALESCE(a.status_changed, now()) END AS changed_at
) t;

CREATE INDEX ix_runtime_objects_target_observed_state ON public.runtime_objects USING btree (target_type, observed_state);

-- The agent_resources rows name the agent twice: by the name with a foreign key and by agent_uuid
-- with none. The name wins when the two differ. The occupied quantities are summed again from the
-- allocations that are still held: the kernel of a held allocation is not finished.
ALTER TABLE public.agent_resources
    ADD COLUMN agent_ref uuid,
    ADD COLUMN resource_slot_type_id uuid;

UPDATE public.agent_resources ar
SET agent_ref = a.id,
    resource_slot_type_id = rst.id,
    prereserved = COALESCE((
        SELECT sum(ra.prereserved)
        FROM public.resource_allocations ra
        JOIN public.kernels k ON k.id = ra.kernel_id
        WHERE ra.free_at IS NULL AND k.agent = ar.agent_id AND ra.slot_name = ar.slot_name
            AND upper(k.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED')
    ), 0),
    reserved = COALESCE((
        SELECT sum(ra.reserved)
        FROM public.resource_allocations ra
        JOIN public.kernels k ON k.id = ra.kernel_id
        WHERE ra.free_at IS NULL AND k.agent = ar.agent_id AND ra.slot_name = ar.slot_name
            AND upper(k.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED')
    ), 0),
    used = COALESCE((
        SELECT sum(COALESCE(ra.used, 0))
        FROM public.resource_allocations ra
        JOIN public.kernels k ON k.id = ra.kernel_id
        WHERE ra.free_at IS NULL AND k.agent = ar.agent_id AND ra.slot_name = ar.slot_name
            AND upper(k.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED')
    ), 0)
FROM public.agents a, public.resource_slot_types rst
WHERE a.name = ar.agent_id AND rst.slot_name = ar.slot_name;

ALTER TABLE public.agent_resources
    DROP CONSTRAINT pk_agent_resources,
    DROP CONSTRAINT uq_agent_resources_id,
    DROP COLUMN agent_id,
    DROP COLUMN agent_uuid,
    DROP COLUMN slot_name,
    ALTER COLUMN agent_ref SET NOT NULL,
    ALTER COLUMN resource_slot_type_id SET NOT NULL,
    ADD CONSTRAINT pk_agent_resources PRIMARY KEY (id),
    ADD CONSTRAINT uq_agent_resources_agent_id UNIQUE (agent_ref, resource_slot_type_id),
    ADD CONSTRAINT fk_agent_resources_agent_ref_agents FOREIGN KEY (agent_ref) REFERENCES public.agents(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_agent_resources_resource_slot_type_id_resource_slot_types FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_agent_resources_quantities_non_negative CHECK (capacity >= 0 AND prereserved >= 0 AND reserved >= 0 AND used >= 0);

ALTER TABLE public.agent_resources RENAME COLUMN agent_ref TO agent_id;
ALTER TABLE public.agent_resources RENAME CONSTRAINT fk_agent_resources_agent_ref_agents TO fk_agent_resources_agent_id_agents;

CREATE INDEX ix_agent_resources_resource_slot_type_id ON public.agent_resources USING btree (resource_slot_type_id);

-- The installed images were never written by main: the values lived in Valkey. The reports of the
-- agents fill the new table.
DROP TABLE public.agent_installed_images;

CREATE TABLE public.agent_image_relations (
    agent_id uuid NOT NULL,
    image_id uuid NOT NULL,
    observed_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_agent_image_relations PRIMARY KEY (agent_id, image_id),
    CONSTRAINT fk_agent_image_relations_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE,
    CONSTRAINT fk_agent_image_relations_image_id_images FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE CASCADE
);

CREATE INDEX ix_agent_image_relations_image_id ON public.agent_image_relations USING btree (image_id);

-- The agent row. The columns of the observation and the key of the old transport go.
ALTER TABLE public.agents
    DROP CONSTRAINT fk_agents_resource_group_id_scaling_groups,
    DROP COLUMN status,
    DROP COLUMN status_changed,
    DROP COLUMN lost_at,
    DROP COLUMN scaling_group,
    DROP COLUMN public_key,
    DROP COLUMN auto_terminate_abusing_kernel,
    ALTER COLUMN name TYPE character varying(320),
    ALTER COLUMN region DROP NOT NULL,
    ALTER COLUMN addr DROP NOT NULL,
    ALTER COLUMN first_contact DROP DEFAULT,
    ALTER COLUMN compute_plugins SET DEFAULT '{}',
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD CONSTRAINT fk_agents_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE RESTRICT;

UPDATE public.agents SET created_at = COALESCE(first_contact, now()), updated_at = COALESCE(first_contact, now());

ALTER TABLE public.agents RENAME COLUMN first_contact TO first_contact_at;

DROP INDEX public.ix_agents_region;
CREATE INDEX ix_agents_created_at ON public.agents USING btree (created_at);
CREATE INDEX ix_agents_first_contact_at ON public.agents USING btree (first_contact_at);

DROP TYPE public.agentstatus;
