-- BEP-1092: a session template takes the ingress gateway groups of apps of its sessions. A
-- template made before is not specified. A purge of a group a template names is not held: the
-- row stays with no group, and a create from the template is rejected.

-- +goose Up

CREATE TABLE public.session_template_ingress_frontends (
    session_template_id uuid NOT NULL,
    position integer NOT NULL,
    app_name text NOT NULL,
    ingress_gateway_group_id uuid,
    CONSTRAINT pk_session_template_ingress_frontends PRIMARY KEY (session_template_id, position),
    CONSTRAINT fk_session_template_ingress_frontends_template_id FOREIGN KEY (session_template_id)
        REFERENCES public.session_templates(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_template_ingress_frontends_group_id FOREIGN KEY (ingress_gateway_group_id)
        REFERENCES public.ingress_gateway_groups(id) ON DELETE SET NULL
);

CREATE INDEX ix_session_template_ingress_frontends_group_id
    ON public.session_template_ingress_frontends USING btree (ingress_gateway_group_id);

ALTER TABLE public.session_templates ADD COLUMN ingress_frontends_specified boolean NOT NULL DEFAULT false;
