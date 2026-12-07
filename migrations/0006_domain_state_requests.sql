-- Soft delete and restore change state in the API (BEP-1086), and desired_state holds
-- only the purge request, NULL while there is none (BEP-1087).

-- +goose Up

ALTER TABLE public.domains
    DROP CONSTRAINT ck_domains_desired_state,
    DROP CONSTRAINT ck_domains_deleted_at,
    ALTER COLUMN desired_state DROP NOT NULL;

-- A restore the worker had not applied is applied, and a soft delete or a purge the worker
-- had not applied leaves the domain deleted.
UPDATE public.domains SET state = 'ready', deleted_at = NULL WHERE desired_state = 'ready';
UPDATE public.domains SET state = 'deleted' WHERE desired_state IN ('deleted', 'purged') AND state = 'ready';
UPDATE public.domains SET deleted_at = now() WHERE state <> 'ready' AND deleted_at IS NULL;
UPDATE public.domains SET desired_state = NULL WHERE desired_state IN ('ready', 'deleted');

ALTER TABLE public.domains
    ADD CONSTRAINT ck_domains_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_domains_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_domains_purge_request CHECK (desired_state IS NULL OR state IN ('deleted', 'purging'));

-- The worker reads the requests to handle.
CREATE INDEX ix_domains_desired_state ON public.domains USING btree (id) WHERE desired_state IS NOT NULL;
