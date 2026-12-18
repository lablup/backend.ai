-- The allowed scope of a network and the network isolation settings of the Kubernetes runtime of an
-- execution environment (BEP-1099). A network accepts the connections of its own members only
-- (`isolated`) or also those of the other kernels of its project (`project`). An execution
-- environment isolates the kernel Pods with NetworkPolicy by default; `network_isolation` false is
-- for a cluster whose CNI does not enforce NetworkPolicy. A NULL `gateway_namespace` is the default
-- namespace of Envoy Gateway of the runtime.

-- +goose Up

ALTER TABLE public.networks
    ADD COLUMN allowed_scope character varying(16) DEFAULT 'isolated' NOT NULL;

ALTER TABLE public.networks
    ADD CONSTRAINT ck_networks_allowed_scope CHECK (allowed_scope IN ('isolated', 'project'));

ALTER TABLE public.execution_environments
    ADD COLUMN network_isolation boolean DEFAULT true NOT NULL,
    ADD COLUMN gateway_namespace text;

ALTER TABLE public.execution_environments
    ADD CONSTRAINT ck_execution_environments_gateway_namespace CHECK (gateway_namespace IS NULL OR gateway_namespace <> '');
