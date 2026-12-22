-- The deployment takes the port its route opens, and the runtime variant the metrics endpoint
-- its model serves (BEP-1104).

-- +goose Up

ALTER TABLE public.deployments ADD COLUMN route_port integer;
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_route_port CHECK (route_port BETWEEN 1 AND 65535);
-- When the ports a route is made of last changed, so the worker puts the route again.
ALTER TABLE public.deployments ADD COLUMN route_changed_at timestamp with time zone;

ALTER TABLE public.runtime_variants ADD COLUMN metrics_port integer;
ALTER TABLE public.runtime_variants ADD COLUMN metrics_path character varying(1024);
ALTER TABLE public.runtime_variants ADD CONSTRAINT ck_runtime_variants_metrics_endpoint CHECK (
    num_nulls(metrics_port, metrics_path) IN (0, 2));
