-- +goose Up

-- A model revision keeps the whole GPU devices of its values in cuda_devices, as
-- deployment_revisions does: the history limit removes the deployment revision made from it.
ALTER TABLE public.model_revisions
    ADD COLUMN cuda_devices integer DEFAULT 0 NOT NULL,
    ADD CONSTRAINT ck_model_revisions_cuda_devices_non_negative CHECK (cuda_devices >= 0);
