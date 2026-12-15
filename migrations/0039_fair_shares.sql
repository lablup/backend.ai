-- The fair share rows refer to the resource group, the domain, the project and the user by id, and
-- the decayed usage of a slot is a row of its own table. A row that points to a target that no
-- longer exists is deleted, with the count in a NOTICE. The weights of the slots in a row are not
-- moved: the weights of the scheduling profile of the group apply.

-- +goose Up

ALTER TABLE public.domain_fair_shares ADD COLUMN domain_id uuid;
ALTER TABLE public.user_fair_shares ADD COLUMN user_id uuid;

UPDATE public.domain_fair_shares f SET domain_id = d.id FROM public.domains d WHERE d.name = f.domain_name;
UPDATE public.user_fair_shares f SET user_id = f.user_uuid;

-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
    bad text;
BEGIN
    DELETE FROM public.domain_fair_shares f
    WHERE f.domain_id IS NULL OR NOT EXISTS (SELECT 1 FROM public.resource_groups g WHERE g.id = f.resource_group_id);
    GET DIAGNOSTICS n = ROW_COUNT;
    RAISE NOTICE 'domain_fair_shares: % rows deleted, their resource group or domain does not exist', n;

    DELETE FROM public.project_fair_shares f
    WHERE NOT EXISTS (SELECT 1 FROM public.resource_groups g WHERE g.id = f.resource_group_id)
       OR NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = f.project_id);
    GET DIAGNOSTICS n = ROW_COUNT;
    RAISE NOTICE 'project_fair_shares: % rows deleted, their resource group or project does not exist', n;

    DELETE FROM public.user_fair_shares f
    WHERE NOT EXISTS (SELECT 1 FROM public.resource_groups g WHERE g.id = f.resource_group_id)
       OR NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = f.project_id)
       OR NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = f.user_id);
    GET DIAGNOSTICS n = ROW_COUNT;
    RAISE NOTICE 'user_fair_shares: % rows deleted, their resource group, project or user does not exist', n;

    SELECT (SELECT count(*) FROM public.domain_fair_shares WHERE resource_weights <> '{}'::jsonb)
         + (SELECT count(*) FROM public.project_fair_shares WHERE resource_weights <> '{}'::jsonb)
         + (SELECT count(*) FROM public.user_fair_shares WHERE resource_weights <> '{}'::jsonb) INTO n;
    RAISE NOTICE 'fair share rows with resource_weights: % rows, the weights of the scheduling profile apply instead', n;

    SELECT string_agg(x.owner, ', ' ORDER BY x.owner) INTO bad FROM (
        SELECT 'resource group ' || g.name || ' domain ' || d.name AS owner
        FROM public.domain_fair_shares f JOIN public.resource_groups g ON g.id = f.resource_group_id JOIN public.domains d ON d.id = f.domain_id
        WHERE f.weight <= 0
        UNION ALL
        SELECT 'resource group ' || g.name || ' project ' || p.name
        FROM public.project_fair_shares f JOIN public.resource_groups g ON g.id = f.resource_group_id JOIN public.projects p ON p.id = f.project_id
        WHERE f.weight <= 0
        UNION ALL
        SELECT 'resource group ' || g.name || ' user ' || u.username
        FROM public.user_fair_shares f JOIN public.resource_groups g ON g.id = f.resource_group_id JOIN public.users u ON u.id = f.user_id
        WHERE f.weight <= 0
    ) x;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'the weight of the fair share of % is 0 or less, want a weight above 0', bad;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.usage_of(v jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN jsonb_typeof(v) = 'object' THEN jsonb_strip_nulls(v) ELSE '{}'::jsonb END
$$;
-- +goose StatementEnd

CREATE TABLE public.domain_fair_share_slots (
    fair_share_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    decayed_usage numeric DEFAULT 0 NOT NULL,
    CONSTRAINT pk_domain_fair_share_slots PRIMARY KEY (fair_share_id, resource_slot_type_id),
    CONSTRAINT fk_domain_fair_share_slots_fair_share_id_domain_fair_shares FOREIGN KEY (fair_share_id) REFERENCES public.domain_fair_shares(id) ON DELETE CASCADE,
    CONSTRAINT fk_domain_fair_share_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE TABLE public.project_fair_share_slots (
    fair_share_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    decayed_usage numeric DEFAULT 0 NOT NULL,
    CONSTRAINT pk_project_fair_share_slots PRIMARY KEY (fair_share_id, resource_slot_type_id),
    CONSTRAINT fk_project_fair_share_slots_fair_share_id_project_fair_shares FOREIGN KEY (fair_share_id) REFERENCES public.project_fair_shares(id) ON DELETE CASCADE,
    CONSTRAINT fk_project_fair_share_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE TABLE public.user_fair_share_slots (
    fair_share_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    decayed_usage numeric DEFAULT 0 NOT NULL,
    CONSTRAINT pk_user_fair_share_slots PRIMARY KEY (fair_share_id, resource_slot_type_id),
    CONSTRAINT fk_user_fair_share_slots_fair_share_id_user_fair_shares FOREIGN KEY (fair_share_id) REFERENCES public.user_fair_shares(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_fair_share_slots_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_domain_fair_share_slots_resource_slot_type_id ON public.domain_fair_share_slots USING btree (resource_slot_type_id);
CREATE INDEX ix_project_fair_share_slots_resource_slot_type_id ON public.project_fair_share_slots USING btree (resource_slot_type_id);
CREATE INDEX ix_user_fair_share_slots_resource_slot_type_id ON public.user_fair_share_slots USING btree (resource_slot_type_id);

-- The usage of a slot that resource_slot_types does not have is dropped: the next calculation
-- writes it again. The count goes to a NOTICE.
INSERT INTO public.domain_fair_share_slots (fair_share_id, resource_slot_type_id, decayed_usage)
SELECT f.id, t.id, (u.value #>> '{}')::numeric
FROM public.domain_fair_shares f
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(f.total_decayed_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key;

INSERT INTO public.project_fair_share_slots (fair_share_id, resource_slot_type_id, decayed_usage)
SELECT f.id, t.id, (u.value #>> '{}')::numeric
FROM public.project_fair_shares f
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(f.total_decayed_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key;

INSERT INTO public.user_fair_share_slots (fair_share_id, resource_slot_type_id, decayed_usage)
SELECT f.id, t.id, (u.value #>> '{}')::numeric
FROM public.user_fair_shares f
CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(f.total_decayed_usage)) u
JOIN public.resource_slot_types t ON t.slot_name = u.key;

-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT (SELECT count(*) FROM public.domain_fair_shares f CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(f.total_decayed_usage)) u
            WHERE NOT EXISTS (SELECT 1 FROM public.resource_slot_types t WHERE t.slot_name = u.key))
         + (SELECT count(*) FROM public.project_fair_shares f CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(f.total_decayed_usage)) u
            WHERE NOT EXISTS (SELECT 1 FROM public.resource_slot_types t WHERE t.slot_name = u.key))
         + (SELECT count(*) FROM public.user_fair_shares f CROSS JOIN LATERAL jsonb_each(pg_temp.usage_of(f.total_decayed_usage)) u
            WHERE NOT EXISTS (SELECT 1 FROM public.resource_slot_types t WHERE t.slot_name = u.key)) INTO n;
    RAISE NOTICE 'fair share slots: % usage entries are dropped, their slot is not in resource_slot_types', n;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.domain_fair_shares
    DROP COLUMN resource_group,
    DROP COLUMN domain_name,
    DROP COLUMN total_decayed_usage,
    DROP COLUMN resource_weights,
    DROP COLUMN half_life_days,
    DROP COLUMN lookback_days,
    DROP COLUMN decay_unit_days,
    ALTER COLUMN domain_id SET NOT NULL,
    ALTER COLUMN fair_share_factor SET DEFAULT 1,
    ALTER COLUMN normalized_usage SET DEFAULT 0,
    ALTER COLUMN lookback_start DROP NOT NULL,
    ALTER COLUMN lookback_start DROP DEFAULT,
    ALTER COLUMN lookback_end DROP NOT NULL,
    ALTER COLUMN lookback_end DROP DEFAULT,
    ALTER COLUMN last_calculated_at DROP NOT NULL,
    ALTER COLUMN last_calculated_at DROP DEFAULT,
    ADD CONSTRAINT uq_domain_fair_shares_resource_group_id_domain_id UNIQUE (resource_group_id, domain_id),
    ADD CONSTRAINT fk_domain_fair_shares_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_domain_fair_shares_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_domain_fair_shares_weight CHECK (weight > 0);

ALTER TABLE public.project_fair_shares
    DROP COLUMN resource_group,
    DROP COLUMN domain_name,
    DROP COLUMN total_decayed_usage,
    DROP COLUMN resource_weights,
    DROP COLUMN half_life_days,
    DROP COLUMN lookback_days,
    DROP COLUMN decay_unit_days,
    ALTER COLUMN fair_share_factor SET DEFAULT 1,
    ALTER COLUMN normalized_usage SET DEFAULT 0,
    ALTER COLUMN lookback_start DROP NOT NULL,
    ALTER COLUMN lookback_start DROP DEFAULT,
    ALTER COLUMN lookback_end DROP NOT NULL,
    ALTER COLUMN lookback_end DROP DEFAULT,
    ALTER COLUMN last_calculated_at DROP NOT NULL,
    ALTER COLUMN last_calculated_at DROP DEFAULT,
    DROP CONSTRAINT uq_project_fair_share_rg_id,
    ADD CONSTRAINT uq_project_fair_shares_resource_group_id_project_id UNIQUE (resource_group_id, project_id),
    ADD CONSTRAINT fk_project_fair_shares_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_project_fair_shares_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_project_fair_shares_weight CHECK (weight > 0);

ALTER TABLE public.user_fair_shares
    DROP COLUMN resource_group,
    DROP COLUMN user_uuid,
    DROP COLUMN domain_name,
    DROP COLUMN total_decayed_usage,
    DROP COLUMN resource_weights,
    DROP COLUMN half_life_days,
    DROP COLUMN lookback_days,
    DROP COLUMN decay_unit_days,
    ALTER COLUMN user_id SET NOT NULL,
    ALTER COLUMN fair_share_factor SET DEFAULT 1,
    ALTER COLUMN normalized_usage SET DEFAULT 0,
    ALTER COLUMN lookback_start DROP NOT NULL,
    ALTER COLUMN lookback_start DROP DEFAULT,
    ALTER COLUMN lookback_end DROP NOT NULL,
    ALTER COLUMN lookback_end DROP DEFAULT,
    ALTER COLUMN last_calculated_at DROP NOT NULL,
    ALTER COLUMN last_calculated_at DROP DEFAULT,
    ADD CONSTRAINT uq_user_fair_shares_resource_group_id_user_id_project_id UNIQUE (resource_group_id, user_id, project_id),
    ADD CONSTRAINT fk_user_fair_shares_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_user_fair_shares_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_user_fair_shares_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_user_fair_shares_weight CHECK (weight > 0);

CREATE INDEX ix_domain_fair_shares_domain_id ON public.domain_fair_shares USING btree (domain_id);
CREATE INDEX ix_domain_fair_shares_resource_group_id_fair_share_factor ON public.domain_fair_shares USING btree (resource_group_id, fair_share_factor);
CREATE INDEX ix_project_fair_shares_resource_group_id_fair_share_factor ON public.project_fair_shares USING btree (resource_group_id, fair_share_factor);
CREATE INDEX ix_user_fair_shares_user_id ON public.user_fair_shares USING btree (user_id);
CREATE INDEX ix_user_fair_shares_resource_group_id_fair_share_factor ON public.user_fair_shares USING btree (resource_group_id, fair_share_factor);

DROP FUNCTION pg_temp.usage_of(jsonb);
