-- The limits of the content of a complete deployment revision: the uid and the main gid are not
-- negative, as in session_profiles, and the bootstrap script holds that of a session profile,
-- which has no length limit of its own.

-- +goose Up

ALTER TABLE public.deployment_revisions
    ALTER COLUMN bootstrap_script TYPE text,
    ADD CONSTRAINT ck_deployment_revisions_container_uid CHECK (container_uid >= 0),
    ADD CONSTRAINT ck_deployment_revisions_container_main_gid CHECK (container_main_gid >= 0);
