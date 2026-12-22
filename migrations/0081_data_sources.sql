-- BEP-1097: the stores of the metrics and the logs, and the data source of each node.

-- +goose Up

-- data_sources: one row per store. `kind` is the data source plugin that reads it, `config` the
-- values that are not secret (the addresses) and `secret` the encrypted credential (BEP-1065).
CREATE TABLE public.data_sources (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(64) NOT NULL,
    signal character varying(16) NOT NULL,
    kind character varying(64) NOT NULL,
    config jsonb DEFAULT '{}' NOT NULL,
    secret text,
    is_default boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_data_sources PRIMARY KEY (id),
    CONSTRAINT uq_data_sources_name UNIQUE (name),
    -- The target of the foreign key of agent_data_sources, which holds the signal too.
    CONSTRAINT uq_data_sources_id_signal UNIQUE (id, signal),
    CONSTRAINT ck_data_sources_name CHECK (char_length(name) BETWEEN 1 AND 64),
    CONSTRAINT ck_data_sources_signal CHECK (signal IN ('metric', 'log')),
    CONSTRAINT ck_data_sources_kind CHECK (kind ~ '^[a-z][a-z0-9_-]*$'),
    CONSTRAINT ck_data_sources_config_object CHECK (jsonb_typeof(config) = 'object'),
    CONSTRAINT ck_data_sources_config_size CHECK (octet_length(config::text) <= 8192)
);

-- At most one default data source for each signal.
CREATE UNIQUE INDEX uq_data_sources_default_signal ON public.data_sources USING btree (signal) WHERE is_default;

-- agent_data_sources: the data source a node sends each signal to. A node with no row uses the
-- default data source.
CREATE TABLE public.agent_data_sources (
    agent_id uuid NOT NULL,
    signal character varying(16) NOT NULL,
    data_source_id uuid NOT NULL,
    CONSTRAINT pk_agent_data_sources PRIMARY KEY (agent_id, signal),
    CONSTRAINT fk_agent_data_sources_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE,
    CONSTRAINT fk_agent_data_sources_data_source_id_data_sources FOREIGN KEY (data_source_id, signal) REFERENCES public.data_sources(id, signal) ON DELETE RESTRICT
);

CREATE INDEX ix_agent_data_sources_data_source_id ON public.agent_data_sources USING btree (data_source_id, signal);

