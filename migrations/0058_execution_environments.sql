-- The execution environments the worker runs sessions on (BEP-1099): a registered Kubernetes cluster
-- or a fake runtime. The credential entity holds the token of the cluster; the row names it. An
-- agent reported by an environment names that environment, and an environment that agents name
-- cannot be deleted. The same holds for a network that an environment holds.

-- +goose Up

CREATE TABLE public.execution_environments (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(63) NOT NULL,
    kind character varying(16) NOT NULL,
    api_address text,
    ca_bundle text,
    credential_id uuid,
    namespace character varying(63),
    resource_group_id uuid NOT NULL,
    data_gid integer,
    node_pool_label text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_execution_environments PRIMARY KEY (id),
    CONSTRAINT uq_execution_environments_name UNIQUE (name),
    CONSTRAINT fk_execution_environments_credential_id_credentials FOREIGN KEY (credential_id) REFERENCES public.credentials(id),
    CONSTRAINT fk_execution_environments_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id),
    CONSTRAINT ck_execution_environments_name CHECK (name ~ '^[a-z0-9]([-a-z0-9]*[a-z0-9])?$'),
    CONSTRAINT ck_execution_environments_kind CHECK (kind IN ('kubernetes', 'fake')),
    CONSTRAINT ck_execution_environments_kubernetes CHECK (kind <> 'kubernetes' OR (api_address IS NOT NULL AND credential_id IS NOT NULL AND namespace IS NOT NULL)),
    CONSTRAINT ck_execution_environments_namespace CHECK (namespace IS NULL OR namespace ~ '^[a-z0-9]([-a-z0-9]*[a-z0-9])?$'),
    CONSTRAINT ck_execution_environments_data_gid CHECK (data_gid IS NULL OR data_gid >= 0)
);

CREATE INDEX ix_execution_environments_credential_id ON public.execution_environments USING btree (credential_id);
CREATE INDEX ix_execution_environments_resource_group_id ON public.execution_environments USING btree (resource_group_id);
CREATE INDEX ix_execution_environments_created_at ON public.execution_environments USING btree (created_at, id);
CREATE INDEX ix_execution_environments_updated_at ON public.execution_environments USING btree (updated_at, id);

-- The environment that reported the agent. An agent no environment reported has none.
ALTER TABLE public.agents ADD COLUMN execution_environment_id uuid;
ALTER TABLE public.agents ADD CONSTRAINT fk_agents_execution_environment_id_execution_environments FOREIGN KEY (execution_environment_id) REFERENCES public.execution_environments(id) ON DELETE RESTRICT;
CREATE INDEX ix_agents_execution_environment_id ON public.agents USING btree (execution_environment_id);

-- The environment whose runtime holds the network, set when the network is created in it. A
-- network made before this column has none.
ALTER TABLE public.networks ADD COLUMN execution_environment_id uuid;
ALTER TABLE public.networks ADD CONSTRAINT fk_networks_execution_environment_id_execution_environments FOREIGN KEY (execution_environment_id) REFERENCES public.execution_environments(id) ON DELETE RESTRICT;
CREATE INDEX ix_networks_execution_environment_id ON public.networks USING btree (execution_environment_id);
