-- +goose Up

-- A deployment revision asks for whole GPU devices in cuda_devices, as kernel_groups does; 0 is a
-- request of the memory of the slot cuda.mem. The replica sessions of the revision ask for them.
ALTER TABLE public.deployment_revisions
    ADD COLUMN cuda_devices integer DEFAULT 0 NOT NULL,
    ADD CONSTRAINT ck_deployment_revisions_cuda_devices_non_negative CHECK (cuda_devices >= 0);
