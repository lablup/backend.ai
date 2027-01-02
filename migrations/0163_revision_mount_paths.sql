-- A complete deployment revision holds the mounts of the session profiles, whose destination
-- and subpath have no length limit. The API keeps its limit on the paths of a request.

-- +goose Up

ALTER TABLE public.deployment_revision_mounts
    ALTER COLUMN mount_destination TYPE text,
    ALTER COLUMN subpath TYPE text;
