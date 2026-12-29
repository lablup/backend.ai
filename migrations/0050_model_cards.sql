-- The model cards: the domain column goes (the project has the domain), the project, vfolder
-- and creator columns are foreign keys named by id, the creator may be removed, and the
-- resource requirements refer to the slot type by its id.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION pg_temp.fail_on_rows(reason text, id_query text) RETURNS void
    LANGUAGE plpgsql
    AS $$
DECLARE
    total bigint;
    listed text;
BEGIN
    EXECUTE pg_catalog.format($f$
        SELECT pg_catalog.count(*),
               pg_catalog.string_agg(x.i::text || COALESCE(' (' || x.n || ')', ''), ', ' ORDER BY x.rn) FILTER (WHERE x.rn <= 20)
        FROM (SELECT t.i, t.n, pg_catalog.row_number() OVER (ORDER BY t.i::text) AS rn FROM (%s) AS t(i, n)) AS x
    $f$, id_query) INTO total, listed;
    IF total > 0 THEN
        RAISE EXCEPTION '%: % rows (at most 20 listed): %', reason, total, listed;
    END IF;
END
$$;
-- +goose StatementEnd

-- main gives a card the domain of its creator unless one is named, which may not be the domain of
-- its project. The domain column goes, so the card has the domain of its project.
-- +goose StatementBegin
DO $$
DECLARE
    differing bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO differing FROM public.model_cards c JOIN public.projects p ON p.id = c.project
    JOIN public.domains d ON d.id = p.domain_id
    WHERE c.domain <> d.name;
    RAISE NOTICE '% model cards had a domain other than the one of their project, and take the one of the project', differing;
END
$$;
-- +goose StatementEnd

SELECT pg_temp.fail_on_rows('model cards that share the name in one project', $q$
    SELECT id, name FROM public.model_cards c
    WHERE EXISTS (SELECT 1 FROM public.model_cards o WHERE o.project = c.project AND o.name = c.name AND o.id <> c.id)
$q$);

SELECT pg_temp.fail_on_rows('model cards whose access_level is not public or internal', $q$
    SELECT id, name FROM public.model_cards WHERE pg_catalog.lower(access_level) NOT IN ('public', 'internal')
$q$);

SELECT pg_temp.fail_on_rows('model card resource requirements with a negative min_quantity', $q$
    SELECT r.id, c.name FROM public.model_card_resource_requirements r JOIN public.model_cards c ON c.id = r.model_card_id WHERE r.min_quantity < 0
$q$);

-- The model cards.
ALTER TABLE public.model_cards DROP CONSTRAINT uq_model_cards_name_domain_project;
ALTER TABLE public.model_cards DROP CONSTRAINT fk_model_cards_domain_domains;
ALTER TABLE public.model_cards DROP COLUMN domain;

ALTER TABLE public.model_cards RENAME COLUMN project TO project_id;
ALTER TABLE public.model_cards RENAME COLUMN vfolder TO vfolder_id;
ALTER TABLE public.model_cards RENAME COLUMN creator TO creator_id;
ALTER TABLE public.model_cards RENAME CONSTRAINT fk_model_cards_project_groups TO fk_model_cards_project_id_projects;
ALTER TABLE public.model_cards RENAME CONSTRAINT fk_model_cards_vfolder_vfolders TO fk_model_cards_vfolder_id_vfolders;

-- A removed user does not remove the card: the creator is only a record of who made it.
ALTER TABLE public.model_cards DROP CONSTRAINT fk_model_cards_creator_users;
ALTER TABLE public.model_cards ALTER COLUMN creator_id DROP NOT NULL;
ALTER TABLE public.model_cards ADD CONSTRAINT fk_model_cards_creator_id_users FOREIGN KEY (creator_id) REFERENCES public.users(id) ON DELETE SET NULL;

UPDATE public.model_cards SET access_level = pg_catalog.lower(access_level);
ALTER TABLE public.model_cards ALTER COLUMN access_level SET DEFAULT 'internal';
ALTER TABLE public.model_cards ADD CONSTRAINT ck_model_cards_access_level CHECK (access_level IN ('public', 'internal'));
ALTER TABLE public.model_cards ADD CONSTRAINT uq_model_cards_project_id_name UNIQUE (project_id, name);

CREATE INDEX ix_model_cards_vfolder_id ON public.model_cards USING btree (vfolder_id);
CREATE INDEX ix_model_cards_creator_id ON public.model_cards USING btree (creator_id);
CREATE INDEX ix_model_cards_name ON public.model_cards USING btree (name, id);
CREATE INDEX ix_model_cards_created_at ON public.model_cards USING btree (created_at, id);
CREATE INDEX ix_model_cards_updated_at ON public.model_cards USING btree (updated_at, id);

-- The resource requirements.
ALTER TABLE public.model_card_resource_requirements ADD COLUMN resource_slot_type_id uuid;

UPDATE public.model_card_resource_requirements r
SET resource_slot_type_id = t.id
FROM public.resource_slot_types t
WHERE t.slot_name = r.slot_name;

ALTER TABLE public.model_card_resource_requirements ALTER COLUMN resource_slot_type_id SET NOT NULL;
ALTER TABLE public.model_card_resource_requirements DROP CONSTRAINT pk_model_card_resource_requirements;
ALTER TABLE public.model_card_resource_requirements DROP CONSTRAINT uq_model_card_resource_requirements_id;
ALTER TABLE public.model_card_resource_requirements DROP CONSTRAINT fk_mc_resource_req_slot_name_resource_slot_types;
ALTER TABLE public.model_card_resource_requirements DROP COLUMN slot_name;
ALTER TABLE public.model_card_resource_requirements DROP COLUMN id;
ALTER TABLE public.model_card_resource_requirements ADD CONSTRAINT pk_model_card_resource_requirements PRIMARY KEY (model_card_id, resource_slot_type_id);
ALTER TABLE public.model_card_resource_requirements ADD CONSTRAINT fk_model_card_resource_requirements_slot_type_id
    FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT;
ALTER TABLE public.model_card_resource_requirements ADD CONSTRAINT ck_model_card_resource_requirements_min_quantity CHECK (min_quantity >= 0);
ALTER TABLE public.model_card_resource_requirements RENAME CONSTRAINT fk_mc_resource_req_model_card_id_model_cards TO fk_model_card_resource_requirements_model_card_id;
CREATE INDEX ix_model_card_resource_requirements_slot_type_id ON public.model_card_resource_requirements USING btree (resource_slot_type_id);

DROP FUNCTION pg_temp.fail_on_rows(text, text);
