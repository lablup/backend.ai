-- +goose Up
-- The index of the default order of the model deployment search, newest first.
CREATE INDEX ix_model_deployments_created_at ON public.model_deployments USING btree (created_at, id);
