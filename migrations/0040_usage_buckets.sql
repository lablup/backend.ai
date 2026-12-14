-- The usage buckets and the kernel usage records refer to the resource group, the domain, the
-- project and the user by id, and the usage of a slot is a row of its own table. The ids have no
-- foreign key: a record stays when its target is deleted. A domain that no longer exists gets one
-- new id for each name, shared by the four tables, and the name and the id go to a NOTICE.
-- A slot that resource_slot_types does not have is added as a slot type that is not enabled, so
-- the usage of it stays.

-- +goose Up

ALTER TABLE public.domain_usage_buckets ADD COLUMN domain_id uuid;
ALTER TABLE public.project_usage_buckets ADD COLUMN domain_id uuid;
ALTER TABLE public.user_usage_buckets ADD COLUMN domain_id uuid, ADD COLUMN user_id uuid;
ALTER TABLE public.kernel_usage_records ADD COLUMN domain_id uuid;

-- The domain of a record of a project is the domain of the project, else the domain of the name.
-- A domain bucket that ends before the creation of the domain of its name (in UTC) belongs to a
-- domain that was deleted. A domain that no longer exists gets one new id for each name.
CREATE TEMPORARY TABLE pg_temp.deleted_domain (
    name text NOT NULL,
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.deleted_domain (name)
SELECT DISTINCT n FROM (
    SELECT b.domain_name AS n FROM public.domain_usage_buckets b
    WHERE NOT EXISTS (SELECT 1 FROM public.domains d WHERE d.name = b.domain_name AND b.period_end >= (d.created_at AT TIME ZONE 'UTC')::date)
    UNION ALL SELECT b.domain_name FROM public.project_usage_buckets b
    WHERE NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = b.project_id)
      AND NOT EXISTS (SELECT 1 FROM public.domains d WHERE d.name = b.domain_name)
    UNION ALL SELECT b.domain_name FROM public.user_usage_buckets b
    WHERE NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = b.project_id)
      AND NOT EXISTS (SELECT 1 FROM public.domains d WHERE d.name = b.domain_name)
    UNION ALL SELECT r.domain_name FROM public.kernel_usage_records r
    WHERE NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = r.project_id)
      AND NOT EXISTS (SELECT 1 FROM public.domains d WHERE d.name = r.domain_name)
) t;

UPDATE public.domain_usage_buckets b
SET domain_id = COALESCE(
    (SELECT d.id FROM public.domains d WHERE d.name = b.domain_name AND b.period_end >= (d.created_at AT TIME ZONE 'UTC')::date),
    (SELECT x.id FROM pg_temp.deleted_domain x WHERE x.name = b.domain_name));

UPDATE public.project_usage_buckets b
SET domain_id = COALESCE(
    (SELECT d.id FROM public.projects p JOIN public.domains d ON d.name = p.domain_name WHERE p.id = b.project_id),
    (SELECT d.id FROM public.domains d WHERE d.name = b.domain_name),
    (SELECT x.id FROM pg_temp.deleted_domain x WHERE x.name = b.domain_name));

UPDATE public.user_usage_buckets b
SET user_id = b.user_uuid,
    domain_id = COALESCE(
    (SELECT d.id FROM public.projects p JOIN public.domains d ON d.name = p.domain_name WHERE p.id = b.project_id),
    (SELECT d.id FROM public.domains d WHERE d.name = b.domain_name),
    (SELECT x.id FROM pg_temp.deleted_domain x WHERE x.name = b.domain_name));

-- kernel_usage_records is the largest table: the index goes first, user_uuid is renamed and one
-- statement fills the rest.
DROP INDEX IF EXISTS public.ix_kernel_usage_rg_id_period;
ALTER TABLE public.kernel_usage_records RENAME COLUMN user_uuid TO user_id;
UPDATE public.kernel_usage_records r
SET domain_id = COALESCE(
    (SELECT d.id FROM public.projects p JOIN public.domains d ON d.name = p.domain_name WHERE p.id = r.project_id),
    (SELECT d.id FROM public.domains d WHERE d.name = r.domain_name),
    (SELECT x.id FROM pg_temp.deleted_domain x WHERE x.name = r.domain_name));

-- +goose StatementBegin
DO $$
DECLARE
    gone record;
BEGIN
    FOR gone IN SELECT name, id FROM pg_temp.deleted_domain ORDER BY name LOOP
        RAISE NOTICE 'usage records of the deleted domain % take the id %', gone.name, gone.id;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- A usage that is not an object holds no slot, and a slot of a null value is skipped.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.usage_of(v jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN jsonb_typeof(v) = 'object' THEN jsonb_strip_nulls(v) ELSE '{}'::jsonb END
$$;
-- +goose StatementEnd

-- A slot of the usage that resource_slot_types does not have. The slot types added here get the
-- node and the edges of a slot type created in the public scope: the node, the self own and
-- govern rows, and the global and public scopes owning and governing it.
CREATE TEMPORARY TABLE pg_temp.new_slot_types (
    id uuid NOT NULL,
    slot_name text NOT NULL
) ON COMMIT DROP;

WITH ins AS (
    INSERT INTO public.resource_slot_types (slot_name, slot_type, enabled)
    SELECT DISTINCT s.slot_name, 'count', false
FROM (
    SELECT e.slot_name FROM public.usage_bucket_entries e
    UNION
    SELECT u.key FROM public.domain_usage_buckets b CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(b.resource_usage)) u
    WHERE NOT EXISTS (SELECT 1 FROM public.usage_bucket_entries e WHERE e.bucket_id = b.id AND e.bucket_type = 'domain')
    UNION
    SELECT u.key FROM public.project_usage_buckets b CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(b.resource_usage)) u
    WHERE NOT EXISTS (SELECT 1 FROM public.usage_bucket_entries e WHERE e.bucket_id = b.id AND e.bucket_type = 'project')
    UNION
    SELECT u.key FROM public.user_usage_buckets b CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(b.resource_usage)) u
    WHERE NOT EXISTS (SELECT 1 FROM public.usage_bucket_entries e WHERE e.bucket_id = b.id AND e.bucket_type = 'user')
    UNION
    SELECT u.key FROM public.kernel_usage_records r CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(r.resource_usage)) u
) s
WHERE NOT EXISTS (SELECT 1 FROM public.resource_slot_types t WHERE t.slot_name = s.slot_name)
    RETURNING id, slot_name
)
INSERT INTO pg_temp.new_slot_types (id, slot_name) SELECT id, slot_name FROM ins;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'resource_slot_type', id FROM pg_temp.new_slot_types
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
JOIN pg_temp.new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN pg_temp.new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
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
JOIN pg_temp.new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name IN ('global', 'public')
) g
ON CONFLICT DO NOTHING;

CREATE TABLE public.domain_usage_bucket_slots (
    usage_bucket_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    resource_usage numeric NOT NULL,
    capacity numeric(24,6) NOT NULL,
    CONSTRAINT pk_domain_usage_bucket_slots PRIMARY KEY (usage_bucket_id, resource_slot_type_id),
    CONSTRAINT fk_domain_usage_bucket_slots_usage_bucket_id FOREIGN KEY (usage_bucket_id) REFERENCES public.domain_usage_buckets(id) ON DELETE CASCADE,
    CONSTRAINT fk_domain_usage_bucket_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_domain_usage_bucket_slots_resource_slot_type_id ON public.domain_usage_bucket_slots USING btree (resource_slot_type_id);

INSERT INTO public.domain_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT e.bucket_id, t.id, e.resource_usage, e.capacity
FROM public.usage_bucket_entries e
JOIN public.domain_usage_buckets b ON b.id = e.bucket_id
JOIN public.resource_slot_types t ON t.slot_name = e.slot_name
WHERE e.bucket_type = 'domain';

INSERT INTO public.domain_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT b.id, t.id, (u.value #>> '{}')::numeric, COALESCE((pg_temp.usage_of(b.capacity_snapshot) -> u.key) #>> '{}', '0')::numeric
FROM public.domain_usage_buckets b
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(b.resource_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key
WHERE NOT EXISTS (SELECT 1 FROM public.usage_bucket_entries e WHERE e.bucket_id = b.id AND e.bucket_type = 'domain');

CREATE TABLE public.project_usage_bucket_slots (
    usage_bucket_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    resource_usage numeric NOT NULL,
    capacity numeric(24,6) NOT NULL,
    CONSTRAINT pk_project_usage_bucket_slots PRIMARY KEY (usage_bucket_id, resource_slot_type_id),
    CONSTRAINT fk_project_usage_bucket_slots_usage_bucket_id FOREIGN KEY (usage_bucket_id) REFERENCES public.project_usage_buckets(id) ON DELETE CASCADE,
    CONSTRAINT fk_project_usage_bucket_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_project_usage_bucket_slots_resource_slot_type_id ON public.project_usage_bucket_slots USING btree (resource_slot_type_id);

INSERT INTO public.project_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT e.bucket_id, t.id, e.resource_usage, e.capacity
FROM public.usage_bucket_entries e
JOIN public.project_usage_buckets b ON b.id = e.bucket_id
JOIN public.resource_slot_types t ON t.slot_name = e.slot_name
WHERE e.bucket_type = 'project';

INSERT INTO public.project_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT b.id, t.id, (u.value #>> '{}')::numeric, COALESCE((pg_temp.usage_of(b.capacity_snapshot) -> u.key) #>> '{}', '0')::numeric
FROM public.project_usage_buckets b
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(b.resource_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key
WHERE NOT EXISTS (SELECT 1 FROM public.usage_bucket_entries e WHERE e.bucket_id = b.id AND e.bucket_type = 'project');

CREATE TABLE public.user_usage_bucket_slots (
    usage_bucket_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    resource_usage numeric NOT NULL,
    capacity numeric(24,6) NOT NULL,
    CONSTRAINT pk_user_usage_bucket_slots PRIMARY KEY (usage_bucket_id, resource_slot_type_id),
    CONSTRAINT fk_user_usage_bucket_slots_usage_bucket_id FOREIGN KEY (usage_bucket_id) REFERENCES public.user_usage_buckets(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_usage_bucket_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_user_usage_bucket_slots_resource_slot_type_id ON public.user_usage_bucket_slots USING btree (resource_slot_type_id);

INSERT INTO public.user_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT e.bucket_id, t.id, e.resource_usage, e.capacity
FROM public.usage_bucket_entries e
JOIN public.user_usage_buckets b ON b.id = e.bucket_id
JOIN public.resource_slot_types t ON t.slot_name = e.slot_name
WHERE e.bucket_type = 'user';

INSERT INTO public.user_usage_bucket_slots (usage_bucket_id, resource_slot_type_id, resource_usage, capacity)
SELECT b.id, t.id, (u.value #>> '{}')::numeric, COALESCE((pg_temp.usage_of(b.capacity_snapshot) -> u.key) #>> '{}', '0')::numeric
FROM public.user_usage_buckets b
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(b.resource_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key
WHERE NOT EXISTS (SELECT 1 FROM public.usage_bucket_entries e WHERE e.bucket_id = b.id AND e.bucket_type = 'user');

CREATE TABLE public.kernel_usage_record_slots (
    kernel_usage_record_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    resource_usage numeric NOT NULL,
    CONSTRAINT pk_kernel_usage_record_slots PRIMARY KEY (kernel_usage_record_id, resource_slot_type_id),
    CONSTRAINT fk_kernel_usage_record_slots_kernel_usage_record_id FOREIGN KEY (kernel_usage_record_id) REFERENCES public.kernel_usage_records(id) ON DELETE CASCADE,
    CONSTRAINT fk_kernel_usage_record_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_kernel_usage_record_slots_resource_slot_type_id ON public.kernel_usage_record_slots USING btree (resource_slot_type_id);

INSERT INTO public.kernel_usage_record_slots (kernel_usage_record_id, resource_slot_type_id, resource_usage)
SELECT r.id, t.id, (u.value #>> '{}')::numeric
FROM public.kernel_usage_records r
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(r.resource_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key;

DROP TABLE public.usage_bucket_entries;

ALTER TABLE public.domain_usage_buckets
    DROP COLUMN domain_name, DROP COLUMN resource_group, DROP COLUMN decay_unit_days,
    DROP COLUMN resource_usage, DROP COLUMN capacity_snapshot,
    ALTER COLUMN domain_id SET NOT NULL,
    ADD CONSTRAINT uq_domain_usage_buckets_domain_group_period UNIQUE (domain_id, resource_group_id, period_start);

ALTER TABLE public.project_usage_buckets
    DROP COLUMN domain_name, DROP COLUMN resource_group, DROP COLUMN decay_unit_days,
    DROP COLUMN resource_usage, DROP COLUMN capacity_snapshot,
    DROP CONSTRAINT uq_project_usage_bucket_rg_id,
    ALTER COLUMN domain_id SET NOT NULL,
    ADD CONSTRAINT uq_project_usage_buckets_project_group_period UNIQUE (project_id, resource_group_id, period_start);

ALTER TABLE public.user_usage_buckets
    DROP COLUMN user_uuid, DROP COLUMN domain_name, DROP COLUMN resource_group, DROP COLUMN decay_unit_days,
    DROP COLUMN resource_usage, DROP COLUMN capacity_snapshot,
    ALTER COLUMN domain_id SET NOT NULL,
    ALTER COLUMN user_id SET NOT NULL,
    ADD CONSTRAINT uq_user_usage_buckets_user_project_group_period UNIQUE (user_id, project_id, resource_group_id, period_start);

ALTER TABLE public.kernel_usage_records
    DROP COLUMN domain_name, DROP COLUMN resource_group, DROP COLUMN resource_usage,
    ALTER COLUMN domain_id SET NOT NULL;

CREATE INDEX ix_domain_usage_buckets_resource_group_id_period_start ON public.domain_usage_buckets USING btree (resource_group_id, period_start);
CREATE INDEX ix_domain_usage_buckets_period_end ON public.domain_usage_buckets USING btree (period_end);
CREATE INDEX ix_domain_usage_buckets_created_at ON public.domain_usage_buckets USING btree (created_at);
CREATE INDEX ix_project_usage_buckets_resource_group_id_period_start ON public.project_usage_buckets USING btree (resource_group_id, period_start);
CREATE INDEX ix_project_usage_buckets_period_end ON public.project_usage_buckets USING btree (period_end);
CREATE INDEX ix_project_usage_buckets_created_at ON public.project_usage_buckets USING btree (created_at);
CREATE INDEX ix_user_usage_buckets_resource_group_id_period_start ON public.user_usage_buckets USING btree (resource_group_id, period_start);
CREATE INDEX ix_user_usage_buckets_period_end ON public.user_usage_buckets USING btree (period_end);
CREATE INDEX ix_user_usage_buckets_created_at ON public.user_usage_buckets USING btree (created_at);
CREATE INDEX ix_kernel_usage_records_resource_group_id_period_start ON public.kernel_usage_records USING btree (resource_group_id, period_start);
CREATE INDEX ix_kernel_usage_records_period_end ON public.kernel_usage_records USING btree (period_end);

DROP FUNCTION pg_temp.usage_of(jsonb);
