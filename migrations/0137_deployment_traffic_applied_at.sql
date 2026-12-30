-- BEP-1092: the next step of a rollout counts from the time the ratio was applied to the
-- addresses of the deployment. NULL until the worker records it.

-- +goose Up

ALTER TABLE public.deployments ADD COLUMN traffic_applied_at timestamp with time zone;
