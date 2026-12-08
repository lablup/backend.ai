-- The lifecycle and time columns of container registries and images (BEP-1086, BEP-1095).

-- +goose Up

-- state keeps its default 'ready': a row created without it is a kept row.
-- A container registry has no soft delete in main, so state is ready or purging and
-- desired_state holds only the purge request, NULL while there is none.
ALTER TABLE public.container_registries
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

-- A registry without a value verifies SSL, as the default of the column says.
UPDATE public.container_registries SET ssl_verify = true WHERE ssl_verify IS NULL;

ALTER TABLE public.container_registries
    ALTER COLUMN ssl_verify SET NOT NULL,
    ADD CONSTRAINT ck_container_registries_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_container_registries_state CHECK (state IN ('ready', 'purging')),
    ADD CONSTRAINT ck_container_registries_purge_request CHECK (state <> 'purging' OR desired_state IS NOT NULL);

CREATE INDEX ix_container_registries_created_at ON public.container_registries USING btree (created_at, id);
CREATE INDEX ix_container_registries_updated_at ON public.container_registries USING btree (updated_at, id);
CREATE INDEX ix_container_registries_desired_state ON public.container_registries USING btree (id) WHERE desired_state IS NOT NULL;

-- status ALIVE becomes state ready and DELETED becomes deleted, with the time of the
-- migration as deleted_at. A value other than DELETED is read as ALIVE.
ALTER TABLE public.images
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN deleted_at timestamp with time zone,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

UPDATE public.images SET state = 'deleted', deleted_at = now() WHERE status = 'DELETED';

ALTER TABLE public.images
    DROP COLUMN status,
    ADD CONSTRAINT ck_images_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_images_state CHECK (state IN ('ready', 'deleted', 'purging')),
    ADD CONSTRAINT ck_images_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_images_purge_request CHECK (desired_state IS NULL OR state IN ('deleted', 'purging'));

-- The order of the search: created_at DESC, the id is the last key.
DROP INDEX public.ix_images_created_at;
CREATE INDEX ix_images_created_at ON public.images USING btree (created_at, id);
CREATE INDEX ix_images_updated_at ON public.images USING btree (updated_at, id);
CREATE INDEX ix_images_desired_state ON public.images USING btree (id) WHERE desired_state IS NOT NULL;
