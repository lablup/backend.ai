-- +goose Up
-- session_apps: the apps of the main kernel of a session, taken from its image and preopen ports
-- when the session is created. ingress_group_id is the group the create names for the app.
CREATE TABLE public.session_apps (
    session_id uuid NOT NULL,
    name text NOT NULL,
    protocol character varying(8) NOT NULL,
    port integer NOT NULL,
    ingress_group_id uuid,
    CONSTRAINT pk_session_apps PRIMARY KEY (session_id, name),
    CONSTRAINT ck_session_apps_name CHECK (name <> ''),
    CONSTRAINT ck_session_apps_protocol CHECK (protocol IN ('http', 'tcp')),
    CONSTRAINT ck_session_apps_port CHECK (port BETWEEN 1 AND 65535),
    CONSTRAINT fk_session_apps_session_id_sessions FOREIGN KEY (session_id) REFERENCES public.sessions (id) ON DELETE CASCADE,
    CONSTRAINT fk_session_apps_ingress_group_id_ingress_groups FOREIGN KEY (ingress_group_id) REFERENCES public.ingress_groups (id) ON DELETE SET NULL
);

CREATE INDEX ix_session_apps_ingress_group_id ON public.session_apps USING btree (ingress_group_id);
