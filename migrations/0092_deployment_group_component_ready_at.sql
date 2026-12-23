-- BEP-1104: the dependency timeout of a component added to a ready group stops once the
-- component was ready.

-- +goose Up

ALTER TABLE public.deployment_group_components ADD COLUMN ready_at timestamp with time zone;
