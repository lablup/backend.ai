-- Drop the legacy columns of domains that desired_state and deleted_at replace
-- (BEP-1086), and give the two required columns the API does not write a default.

-- +goose Up

ALTER TABLE public.domains
    DROP COLUMN dotfiles,
    DROP COLUMN allowed_docker_registries,
    DROP COLUMN is_active,
    DROP COLUMN status;

ALTER TABLE public.domains
    ALTER COLUMN allowed_vfolder_hosts SET DEFAULT '{}',
    ALTER COLUMN total_resource_slots SET DEFAULT '{}';
