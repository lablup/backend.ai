-- The artifact storage an import with no vfolder goes to moves from the manager flag
-- `-artifact-storage` to the row: `is_default` marks it, and at most one row carries the mark.

-- +goose Up

ALTER TABLE public.artifact_storages
    ADD COLUMN is_default boolean DEFAULT false NOT NULL;

CREATE UNIQUE INDEX uq_artifact_storages_is_default ON public.artifact_storages USING btree (is_default) WHERE is_default;
