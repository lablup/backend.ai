-- BEP-1104: the time a deployment revision became the current revision of its deployment.

-- +goose Up

ALTER TABLE public.deployment_revisions ADD COLUMN activated_at timestamp with time zone;
