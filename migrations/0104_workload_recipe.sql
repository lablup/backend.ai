-- The recipe a workload started from (BEP-1106): the revision, the configuration of it and the
-- names of the settings the user changed. It adds three columns to sessions, deployment_revisions
-- and model_revisions and changes no row. A purge of the recipe empties the revision and the
-- configuration and keeps the names.
--
-- Apply it with the manager and the worker stopped: it holds an ACCESS EXCLUSIVE lock on the
-- three tables until the commit.

-- +goose Up

ALTER TABLE public.sessions
    ADD COLUMN recipe_revision_id uuid,
    ADD COLUMN recipe_configuration_id uuid,
    ADD COLUMN recipe_changed_fields text[] DEFAULT '{}' NOT NULL,
    -- The configuration is one of the revision, and both are set or both are NULL.
    ADD CONSTRAINT fk_sessions_recipe_configuration_id_revision_id
        FOREIGN KEY (recipe_configuration_id, recipe_revision_id)
        REFERENCES public.recipe_configurations(id, revision_id) MATCH FULL ON DELETE SET NULL;

ALTER TABLE public.deployment_revisions
    ADD COLUMN recipe_revision_id uuid,
    ADD COLUMN recipe_configuration_id uuid,
    ADD COLUMN recipe_changed_fields text[] DEFAULT '{}' NOT NULL,
    -- The configuration is one of the revision, and both are set or both are NULL.
    ADD CONSTRAINT fk_deployment_revisions_recipe_configuration_id_revision_id
        FOREIGN KEY (recipe_configuration_id, recipe_revision_id)
        REFERENCES public.recipe_configurations(id, revision_id) MATCH FULL ON DELETE SET NULL;

ALTER TABLE public.model_revisions
    ADD COLUMN recipe_revision_id uuid,
    ADD COLUMN recipe_configuration_id uuid,
    ADD COLUMN recipe_changed_fields text[] DEFAULT '{}' NOT NULL,
    -- The configuration is one of the revision, and both are set or both are NULL.
    ADD CONSTRAINT fk_model_revisions_recipe_configuration_id_revision_id
        FOREIGN KEY (recipe_configuration_id, recipe_revision_id)
        REFERENCES public.recipe_configurations(id, revision_id) MATCH FULL ON DELETE SET NULL;

CREATE INDEX ix_sessions_recipe_revision_id ON public.sessions USING btree (recipe_revision_id, recipe_configuration_id) WHERE recipe_revision_id IS NOT NULL;

CREATE INDEX ix_deployment_revisions_recipe_revision_id ON public.deployment_revisions USING btree (recipe_revision_id, recipe_configuration_id) WHERE recipe_revision_id IS NOT NULL;

CREATE INDEX ix_model_revisions_recipe_revision_id ON public.model_revisions USING btree (recipe_revision_id, recipe_configuration_id) WHERE recipe_revision_id IS NOT NULL;
