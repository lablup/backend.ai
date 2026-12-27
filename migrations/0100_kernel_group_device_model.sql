-- The device model a kernel group asks for (BEP-1105). It adds a nullable column and changes no
-- row. NULL asks for no particular model.
--
-- Apply it with the manager and the worker stopped: it holds an ACCESS EXCLUSIVE lock on
-- kernel_groups, a large table, until the commit, the build of its index included.

-- +goose Up

ALTER TABLE public.kernel_groups
    ADD COLUMN device_model_id uuid,
    ADD CONSTRAINT fk_kernel_groups_device_model_id_device_models FOREIGN KEY (device_model_id)
        REFERENCES public.device_models(id) ON DELETE RESTRICT;

CREATE INDEX ix_kernel_groups_device_model_id ON public.kernel_groups USING btree (device_model_id) WHERE device_model_id IS NOT NULL;
