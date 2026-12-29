-- BEP-1092: the backends and frontends of the addresses of apps, the claims that hold their names
-- and ports, the means to access a frontend and the component tokens of the ingresses.

-- +goose Up

-- What takes the requests of an address: one app of a session or one port of a deployment. A NULL
-- port of a deployment is the first port of its revision.
CREATE TABLE public.ingress_backends (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    entity_type character varying(32) NOT NULL,
    entity_id uuid NOT NULL,
    app_name character varying(64),
    port integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_backends PRIMARY KEY (id),
    CONSTRAINT uq_ingress_backends_entity_app_port UNIQUE NULLS NOT DISTINCT (entity_type, entity_id, app_name, port),
    CONSTRAINT fk_ingress_backends_virtual_entities FOREIGN KEY (entity_type, entity_id) REFERENCES public.virtual_entities(entity_type, entity_id) ON DELETE CASCADE,
    CONSTRAINT ck_ingress_backends_entity_type CHECK (entity_type IN ('session', 'deployment')),
    CONSTRAINT ck_ingress_backends_app_name CHECK ((entity_type = 'session') = (app_name IS NOT NULL) AND app_name <> ''),
    CONSTRAINT ck_ingress_backends_port CHECK (port IS NULL OR (entity_type = 'deployment' AND port BETWEEN 1 AND 65535))
);

-- One address of a backend through a group. previous_ingress_group_id, previous_subdomain and
-- previous_port are the address the frontend keeps until the worker closes it. A frontend does not go with its backend: the
-- route of a cluster is removed before the row.
CREATE TABLE public.ingress_frontends (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    ingress_backend_id uuid NOT NULL,
    ingress_group_id uuid NOT NULL,
    subdomain character varying(63) NOT NULL,
    port integer NOT NULL,
    previous_ingress_group_id uuid,
    previous_subdomain character varying(63),
    previous_port integer,
    url character varying(512),
    state character varying(16) DEFAULT 'pending' NOT NULL,
    failure_reason text,
    changed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_frontends PRIMARY KEY (id),
    CONSTRAINT uq_ingress_frontends_ingress_backend_id_ingress_group_id UNIQUE (ingress_backend_id, ingress_group_id),
    CONSTRAINT fk_ingress_frontends_ingress_backend_id_ingress_backends FOREIGN KEY (ingress_backend_id) REFERENCES public.ingress_backends(id),
    CONSTRAINT fk_ingress_frontends_ingress_group_id_ingress_groups FOREIGN KEY (ingress_group_id) REFERENCES public.ingress_groups(id),
    CONSTRAINT fk_ingress_frontends_previous_ingress_group_id_ingress_groups FOREIGN KEY (previous_ingress_group_id) REFERENCES public.ingress_groups(id),
    CONSTRAINT ck_ingress_frontends_previous CHECK (num_nulls(previous_ingress_group_id, previous_subdomain, previous_port) IN (0, 3)),
    CONSTRAINT ck_ingress_frontends_state CHECK (state IN ('pending', 'applied', 'failed', 'releasing'))
);

CREATE INDEX ix_ingress_frontends_ingress_group_id ON public.ingress_frontends USING btree (ingress_group_id);
CREATE INDEX ix_ingress_frontends_previous_ingress_group_id ON public.ingress_frontends USING btree (previous_ingress_group_id) WHERE previous_ingress_group_id IS NOT NULL;

-- The names and ports the frontends hold, current and previous ones alike, so that one frontend
-- has each in a group. A frontend that changes its group holds rows of both groups. The frontends
-- refer to their own rows, checked at the commit.
CREATE TABLE public.ingress_frontend_subdomains (
    ingress_group_id uuid NOT NULL,
    subdomain character varying(63) NOT NULL,
    ingress_frontend_id uuid NOT NULL,
    CONSTRAINT pk_ingress_frontend_subdomains PRIMARY KEY (ingress_group_id, subdomain),
    CONSTRAINT uq_ingress_frontend_subdomains_ingress_frontend_id UNIQUE (ingress_frontend_id, ingress_group_id, subdomain),
    CONSTRAINT fk_ingress_frontend_subdomains_ingress_frontends FOREIGN KEY (ingress_frontend_id) REFERENCES public.ingress_frontends(id) ON DELETE CASCADE,
    CONSTRAINT fk_ingress_frontend_subdomains_ingress_group_id_ingress_groups FOREIGN KEY (ingress_group_id) REFERENCES public.ingress_groups(id),
    CONSTRAINT ck_ingress_frontend_subdomains_subdomain CHECK (subdomain ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$')
);

CREATE TABLE public.ingress_frontend_ports (
    ingress_group_id uuid NOT NULL,
    port integer NOT NULL,
    ingress_frontend_id uuid NOT NULL,
    CONSTRAINT pk_ingress_frontend_ports PRIMARY KEY (ingress_frontend_id, ingress_group_id, port),
    CONSTRAINT fk_ingress_frontend_ports_ingress_frontends FOREIGN KEY (ingress_frontend_id) REFERENCES public.ingress_frontends(id) ON DELETE CASCADE,
    CONSTRAINT fk_ingress_frontend_ports_ingress_group_id_ingress_groups FOREIGN KEY (ingress_group_id) REFERENCES public.ingress_groups(id),
    CONSTRAINT ck_ingress_frontend_ports_port CHECK (port BETWEEN 1 AND 65535)
);

-- The frontends of a group share port 443.
CREATE UNIQUE INDEX uq_ingress_frontend_ports_ingress_group_id_port ON public.ingress_frontend_ports USING btree (ingress_group_id, port) WHERE port <> 443;
CREATE INDEX ix_ingress_frontend_ports_ingress_group_id ON public.ingress_frontend_ports USING btree (ingress_group_id);

ALTER TABLE public.ingress_frontends
    ADD CONSTRAINT fk_ingress_frontends_subdomain FOREIGN KEY (id, ingress_group_id, subdomain) REFERENCES public.ingress_frontend_subdomains(ingress_frontend_id, ingress_group_id, subdomain) DEFERRABLE INITIALLY DEFERRED,
    ADD CONSTRAINT fk_ingress_frontends_previous_subdomain FOREIGN KEY (id, previous_ingress_group_id, previous_subdomain) REFERENCES public.ingress_frontend_subdomains(ingress_frontend_id, ingress_group_id, subdomain) DEFERRABLE INITIALLY DEFERRED,
    ADD CONSTRAINT fk_ingress_frontends_port FOREIGN KEY (id, ingress_group_id, port) REFERENCES public.ingress_frontend_ports(ingress_frontend_id, ingress_group_id, port) DEFERRABLE INITIALLY DEFERRED,
    ADD CONSTRAINT fk_ingress_frontends_previous_port FOREIGN KEY (id, previous_ingress_group_id, previous_port) REFERENCES public.ingress_frontend_ports(ingress_frontend_id, ingress_group_id, port) DEFERRABLE INITIALLY DEFERRED;

-- A token of a program for a frontend, kept as its SHA-256. user_id is the user of a personal
-- token, and deployment_group_id the group that issued it, whose tokens alone do not expire.
-- A token issued with UPDATE on the target, and one moved from an earlier version, has neither.
CREATE TABLE public.ingress_access_tokens (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    ingress_frontend_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    expires_at timestamp with time zone,
    user_id uuid,
    deployment_group_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_access_tokens PRIMARY KEY (id),
    CONSTRAINT uq_ingress_access_tokens_ingress_frontend_id_token_hash UNIQUE (ingress_frontend_id, token_hash),
    CONSTRAINT fk_ingress_access_tokens_ingress_frontend_id_ingress_frontends FOREIGN KEY (ingress_frontend_id) REFERENCES public.ingress_frontends(id) ON DELETE CASCADE,
    CONSTRAINT fk_ingress_access_tokens_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT fk_ingress_access_tokens_deployment_group_id_deployment_groups FOREIGN KEY (deployment_group_id) REFERENCES public.deployment_groups(id) ON DELETE CASCADE,
    CONSTRAINT ck_ingress_access_tokens_token_hash CHECK (pg_catalog.octet_length(token_hash) = 32),
    CONSTRAINT ck_ingress_access_tokens_issuer CHECK (user_id IS NULL OR deployment_group_id IS NULL),
    CONSTRAINT ck_ingress_access_tokens_expires_at CHECK (expires_at IS NOT NULL OR deployment_group_id IS NOT NULL)
);

CREATE INDEX ix_ingress_access_tokens_user_id ON public.ingress_access_tokens USING btree (user_id);
CREATE INDEX ix_ingress_access_tokens_deployment_group_id ON public.ingress_access_tokens USING btree (deployment_group_id);

-- The access of a browser through a login: the SHA-256 of the one-time code, the state and the
-- app cookie, and the path and query to return to after the login. The code is removed once used.
CREATE TABLE public.ingress_access_logins (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    ingress_frontend_id uuid NOT NULL,
    login_session_id uuid NOT NULL,
    code_hash bytea,
    code_expires_at timestamp with time zone,
    state_hash bytea NOT NULL,
    cookie_hash bytea,
    return_path text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_access_logins PRIMARY KEY (id),
    CONSTRAINT uq_ingress_access_logins_code_hash UNIQUE (code_hash),
    CONSTRAINT uq_ingress_access_logins_cookie_hash UNIQUE (cookie_hash),
    CONSTRAINT fk_ingress_access_logins_ingress_frontend_id_ingress_frontends FOREIGN KEY (ingress_frontend_id) REFERENCES public.ingress_frontends(id) ON DELETE CASCADE,
    CONSTRAINT fk_ingress_access_logins_login_session_id_login_sessions FOREIGN KEY (login_session_id) REFERENCES public.login_sessions(id) ON DELETE CASCADE,
    CONSTRAINT ck_ingress_access_logins_code_hash CHECK (pg_catalog.octet_length(code_hash) = 32),
    CONSTRAINT ck_ingress_access_logins_code_expires_at CHECK ((code_hash IS NULL) = (code_expires_at IS NULL)),
    CONSTRAINT ck_ingress_access_logins_state_hash CHECK (pg_catalog.octet_length(state_hash) = 32),
    CONSTRAINT ck_ingress_access_logins_cookie_hash CHECK (pg_catalog.octet_length(cookie_hash) = 32),
    -- A path of the same host: `//host` and `/\host` leave it.
    -- A browser drops tabs and line breaks from a URL, so a control character hides such a path.
    CONSTRAINT ck_ingress_access_logins_return_path CHECK (return_path ~ '^/($|[^/\\])' AND return_path !~ '[[:cntrl:]]')
);

CREATE INDEX ix_ingress_access_logins_ingress_frontend_id ON public.ingress_access_logins USING btree (ingress_frontend_id);
CREATE INDEX ix_ingress_access_logins_login_session_id ON public.ingress_access_logins USING btree (login_session_id);

-- The component tokens the Envoy of an authenticated ingress calls ext_authz with. An ingress
-- may have more than one, so that the old one is taken until the Gateway has the new one.
CREATE TABLE public.ingress_component_tokens (
    ingress_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingress_component_tokens PRIMARY KEY (ingress_id, token_hash),
    CONSTRAINT fk_ingress_component_tokens_ingress_id_ingresses FOREIGN KEY (ingress_id) REFERENCES public.ingresses(id) ON DELETE CASCADE,
    CONSTRAINT ck_ingress_component_tokens_token_hash CHECK (pg_catalog.octet_length(token_hash) = 32)
);
