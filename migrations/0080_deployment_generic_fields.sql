-- The revision takes the ports, the health check and the metrics endpoint of a deployment that
-- names no model, and the deployment the manager that owns it (BEP-1104).

-- +goose Up

CREATE TABLE public.deployment_revision_ports (
    deployment_revision_id uuid NOT NULL,
    position integer NOT NULL,
    port integer NOT NULL,
    protocol character varying(8) NOT NULL,
    CONSTRAINT pk_deployment_revision_ports PRIMARY KEY (deployment_revision_id, position),
    CONSTRAINT uq_deployment_revision_ports_port UNIQUE (deployment_revision_id, port),
    CONSTRAINT fk_deployment_revision_ports_deployment_revision_id FOREIGN KEY (deployment_revision_id)
        REFERENCES public.deployment_revisions(id) ON DELETE CASCADE,
    CONSTRAINT ck_deployment_revision_ports_port CHECK (port BETWEEN 1 AND 65535),
    CONSTRAINT ck_deployment_revision_ports_protocol CHECK (protocol IN ('tcp', 'http', 'preopen', 'vnc', 'rdp'))
);

ALTER TABLE public.deployment_revisions ALTER COLUMN runtime_variant_id DROP NOT NULL;
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_port integer;
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_path character varying(1024);
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_interval double precision;
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_max_retries integer;
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_initial_delay double precision;
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_max_wait_time double precision;
ALTER TABLE public.deployment_revisions ADD COLUMN health_check_expected_status_code integer;
ALTER TABLE public.deployment_revisions ADD COLUMN metrics_port integer;
ALTER TABLE public.deployment_revisions ADD COLUMN metrics_path character varying(1024);
ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_health_check CHECK (
    num_nulls(health_check_port, health_check_path, health_check_interval, health_check_max_retries,
        health_check_initial_delay, health_check_max_wait_time, health_check_expected_status_code) IN (0, 7));
ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_metrics_endpoint CHECK (
    num_nulls(metrics_port, metrics_path) IN (0, 2));

ALTER TABLE public.deployments ADD COLUMN managed_by character varying(32);
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_managed_by CHECK (managed_by IN ('model_deployment'));
