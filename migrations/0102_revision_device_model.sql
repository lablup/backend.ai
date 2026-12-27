-- The device model a revision of a deployment and of a model deployment asks for (BEP-1105). It
-- adds two nullable columns and changes no row. NULL asks for no particular model.
--
-- Apply it with the manager and the worker stopped: it holds an ACCESS EXCLUSIVE lock on
-- deployment_revisions and model_revisions until the commit.

-- +goose Up

ALTER TABLE public.deployment_revisions
    ADD COLUMN device_model_id uuid,
    ADD CONSTRAINT fk_deployment_revisions_device_model_id_device_models FOREIGN KEY (device_model_id)
        REFERENCES public.device_models(id) ON DELETE RESTRICT;

ALTER TABLE public.model_revisions
    ADD COLUMN device_model_id uuid,
    ADD CONSTRAINT fk_model_revisions_device_model_id_device_models FOREIGN KEY (device_model_id)
        REFERENCES public.device_models(id) ON DELETE RESTRICT;

CREATE INDEX ix_deployment_revisions_device_model_id ON public.deployment_revisions USING btree (device_model_id) WHERE device_model_id IS NOT NULL;

CREATE INDEX ix_model_revisions_device_model_id ON public.model_revisions USING btree (device_model_id) WHERE device_model_id IS NOT NULL;

-- The components still to be made, read by a merge and a purge of a device model.
CREATE INDEX ix_deployment_group_components_waiting ON public.deployment_group_components USING btree (id) WHERE state = 'waiting';
