-- The orders of the deployment group search by name, state and the time of the last update
-- (ix_deployment_groups_created_at serves createdAt).

-- +goose Up

CREATE INDEX ix_deployment_groups_name ON public.deployment_groups USING btree (name, id);
CREATE INDEX ix_deployment_groups_state ON public.deployment_groups USING btree (state, id);
CREATE INDEX ix_deployment_groups_updated_at ON public.deployment_groups USING btree (updated_at, id);
